package bootstrapper

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"

	"github.com/getoptimum/optimum-common/pkg/identity"
	"github.com/getoptimum/optimum-common/pkg/logger"
	commonnet "github.com/getoptimum/optimum-common/pkg/net"
	"github.com/getoptimum/optimum-common/pkg/syncx"
	"github.com/getoptimum/optimum-gateway/pkg/config"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/forks"
	"github.com/getoptimum/optimum-gateway/pkg/service/auth_token"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

var getExternalIPs = commonnet.GetExternalIPs

const (
	// exposeNodesAmount we can ask bootstrap server to give us 7 mump2p gateway peers
	// some of them may be unavailable due to not updated
	// until we have 1 working node - we will be able to join the mump2p mesh
	exposeNodesAmount = "7"
)

type Service struct {
	ctx        context.Context
	cancel     context.CancelFunc
	log        logger.AppLogger
	cfg        *config.AppConfig
	authMgr    *auth_token.Service
	srvForkMgr *forks.Service

	nodeMumP2PStr string // This gateway's mump2p peer ID
	startedAtMs   int64  // Unix ms at service start; slots started earlier are not reported
	blockEvents   chan *blockArrival
	trackedSlots  *syncx.TTLMap[uint64, *entities.LatencyComparator]

	// queued block-latency snapshots, flushed in bulk once a minute and on shutdown
	resendList   *syncx.RWSlice[entities.LatencyComparator]
	exporterDone chan struct{}
}

func NewService(
	ctx context.Context,
	log logger.AppLogger,
	cfg *config.AppConfig,
	authMgr *auth_token.Service,
	srvForkMgr *forks.Service,
) *Service {
	svcCtx, cancel := context.WithCancel(ctx)
	srv := &Service{
		ctx:        svcCtx,
		cancel:     cancel,
		log:        log.With(logger.WithService("bootstrapper")),
		cfg:        cfg,
		authMgr:    authMgr,
		srvForkMgr: srvForkMgr,

		startedAtMs:  time.Now().UnixMilli(),
		blockEvents:  make(chan *blockArrival, 1024),
		trackedSlots: syncx.NewTTLMap[uint64, *entities.LatencyComparator](5*time.Minute, 1*time.Minute),

		resendList:   syncx.NewRWSlice[entities.LatencyComparator](),
		exporterDone: make(chan struct{}),
	}
	go srv.runBlockLatencyExporter()
	go srv.bgHandleBlockEvents()
	return srv
}

// Stop cancels the exporter loop and waits for its final flush to finish.
func (s *Service) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.exporterDone != nil {
		<-s.exporterDone
	}
}

func (s *Service) SetGatewayPeerIDStr(peerIDStr string) {
	s.nodeMumP2PStr = peerIDStr
}

// RegisterAndGetMumP2PPeers registers this gateway with bootstrap and returns mesh peers
// plus the addresses it sent for registration, which the mesh host must advertise.
// Outbound-only returns no addresses; bootstrap still receives mump2p_addr and not_dialable.
func (s *Service) RegisterAndGetMumP2PPeers() ([]string, []ma.Multiaddr, error) {
	predictedAddress, publicIP, err := s.predictMumP2PAddrInfo()
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()

	registerURL := utils.BootstrapRegisterURL(s.cfg.RemoteBootstrapURL)
	payload := entities.GatewayInfo{
		GatewayID:   s.cfg.GatewayID,
		P2PAddr:     commonnet.AddressInfoToString(predictedAddress),
		ClusterID:   s.cfg.GatewayClusterID,
		ChainID:     s.srvForkMgr.AppChain().String(),
		Version:     s.cfg.Version,
		CommitHash:  s.cfg.CommitHash,
		NotDialable: s.cfg.MumP2PNotDialable,
	}
	registerResult, code, err := utils.RetryPostRequest[map[string]string](ctx, registerURL, payload, s.bearerAuthHeader(ctx))
	res, errE := s.exposeGatewayPeers()
	if errE != nil {
		s.log.Error("failed to get mump2p peers from bootstrap server", errE)
	}

	if !utils.IsPostSuccess(code) {
		// we can't get info from bootstrap server - either protocol changed or server is down
		if registerResult != nil {
			payloadBytes, _ := json.Marshal(payload)
			s.log.Info(
				"response from bootstrap server",
				logger.WithString("payload", string(payloadBytes)),
				logger.WithString("response", fmt.Sprintf("%v", *registerResult)),
			)
		}
		if len(res) == 0 {
			// we not able self register to bootstrap
			// we not able get peers list from any source
			// we can't work in such degraded mode, fatal here
			s.log.Error("failed to register gateway and get mump2p peers from bootstrap server", fmt.Errorf("status code: %d, error: %w", code, err))
			return nil, nil, fmt.Errorf("failed to register mump2p peers from bootstrap server")
		}
	} else {
		s.log.Info(
			"registered gateway to bootstrap server",
			logger.WithString("public_ip", publicIP),
			logger.WithString("predicted_peer_id", predictedAddress.ID.String()),
		)
	}
	go s.heartbeatBootstrapServer(registerURL, &payload)

	if res == nil {
		s.log.Error("failed to get mump2p peers from bootstrap server: response is nil", fmt.Errorf("status code: %d, error: %w", code, err))
		return nil, nil, fmt.Errorf("failed to get mump2p peers from bootstrap server")
	}
	s.log.Info("got mump2p peers from bootstrap server", logger.WithInt("peers_count", len(res)))
	result := make([]string, 0, len(res))
	for _, gateway := range res {
		// try parse p2pAddress. if bootnode for some reason will serve corrupted data, mump2p node will not be able to start
		// we can skip such nodes, but we just log error here
		addr, err := commonnet.AddressInfoFromString(gateway.P2PAddr)
		if err != nil {
			s.log.Error(
				"invalid mump2p_addr from bootstrap server, skipping this node",
				fmt.Errorf("gateway_id: %s, mump2p_addr: %s, error: %w", gateway.GatewayID, gateway.P2PAddr, err),
			)
			continue
		}
		// check that no other gateway registered with same gateway_id but different mump2p key
		if gateway.GatewayID == s.cfg.GatewayID && addr.ID.String() != predictedAddress.ID.String() {
			s.log.Error("gateway with same ID already exists", fmt.Errorf("change gateway_id in config"))
			return nil, nil, fmt.Errorf("gateway with same ID already exists")
		}
		if gateway.NotDialable {
			continue // an older bootstrap may still expose outbound-only gateways
		}
		result = append(result, gateway.P2PAddr) // we can add self, it will be just excluded in libp2p
	}
	advertised := predictedAddress.Addrs
	if s.cfg.MumP2PNotDialable {
		// Bootstrap still stores the address (it carries the peer ID) and omits this gateway from expose-nodes.
		advertised = nil
		s.log.Info("mump2p outbound-only: registering without announcing a dialable address")
	}
	return result, advertised, nil
}

// predictMumP2PAddrInfo gets future mump2p node information.
// we can't start the mump2p node without bootnodes.
// so we need to predict our future peer info and register it on bootstrap server to get bootnodes list
// after that start the mump2p node with this bootnodes list.
// if we fail to predict our future peer info, we can't start the mump2p node at all, so we fatal here
func (s *Service) predictMumP2PAddrInfo() (peerInfo peer.AddrInfo, publicIP string, err error) {
	if s.cfg.MumP2PAnnounceIP != "" {
		return s.announcedMumP2PAddrInfo()
	}
	// GetExternalIPs already falls back to interface IPs; failing here avoids registering loopback.
	publicIPV4, publicIPV6, err := getExternalIPs()
	if err != nil {
		return peer.AddrInfo{}, "", fmt.Errorf("unable to detect public IP: %w", err)
	}
	s.log.Info(
		"public IP address detected from prediction",
		logger.WithString("public_ip", publicIPV4),
		logger.WithString("public_ip_v6", publicIPV6),
	)

	id, err := s.mumP2PPeerID()
	if err != nil {
		return peer.AddrInfo{}, "", err
	}
	publicHost := publicIPV4
	if strings.TrimSpace(publicHost) == "" {
		publicHost = publicIPV6
	}
	if strings.TrimSpace(publicHost) == "" {
		s.log.Error("unable to determine public IP for bootstrap registration", fmt.Errorf("empty IPv4 and IPv6"))
		return peer.AddrInfo{}, "", fmt.Errorf("empty IPv4 and IPv6")
	}
	addrs, err := commonnet.BuildAdvertisedAddresses(s.log, publicIPV4, publicIPV6, s.cfg.AgentMumP2PPort)
	if err != nil {
		return peer.AddrInfo{}, "", err
	}
	return peer.AddrInfo{ID: id, Addrs: addrs}, publicHost, nil
}

func (s *Service) announcedMumP2PAddrInfo() (peer.AddrInfo, string, error) {
	port := s.cfg.MumP2PAnnouncePort
	if port == 0 {
		port = s.cfg.AgentMumP2PPort
	}
	addrs, err := commonnet.MultiAddressBuilder(net.ParseIP(s.cfg.MumP2PAnnounceIP), port)
	if err != nil {
		return peer.AddrInfo{}, "", fmt.Errorf("invalid mump2p announce address: %w", err)
	}
	id, err := s.mumP2PPeerID()
	if err != nil {
		return peer.AddrInfo{}, "", err
	}
	s.log.Info("using configured mump2p announce address", logger.WithString("announce_addr", addrs[0].String()))
	if net.ParseIP(s.cfg.MumP2PAnnounceIP).IsPrivate() {
		s.log.Info("mump2p announce IP is private; gateways outside this network cannot dial it", logger.WithString("announce_ip", s.cfg.MumP2PAnnounceIP))
	}
	return peer.AddrInfo{ID: id, Addrs: addrs}, s.cfg.MumP2PAnnounceIP, nil
}

func (s *Service) mumP2PPeerID() (peer.ID, error) {
	if _, err := identity.EnsureIdentity(s.cfg.IdentityMumP2PDir); err != nil {
		s.log.Error("unable to ensure identity info", err)
		return "", fmt.Errorf("unable to ensure identity info: %w", err)
	}
	identityKey, err := identity.ExtractIdentityFromDir(s.cfg.IdentityMumP2PDir)
	if err != nil {
		s.log.Error("unable to load identity info", err)
		return "", fmt.Errorf("unable to load identity info: %w", err)
	}
	return identityKey.ID, nil
}

// exposeGatewayPeers tries to get peers list from bootstrap server and fallback to GitHub raw if it fails
func (s *Service) exposeGatewayPeers() ([]*entities.GatewayInfo, error) {
	exposeURLs := []struct {
		url  string
		auth bool
	}{
		{
			url:  utils.BootstrapExposeNodesURL(s.cfg.RemoteBootstrapURL, s.cfg.GatewayClusterID, s.cfg.Version, exposeNodesAmount),
			auth: true,
		},
		{
			// fallback to GitHub raw in case bootstrap server is down or not updated
			url: utils.ForkDigestHubPeersRawURL(s.srvForkMgr.AppChain(), s.cfg.GatewayClusterID),
		},
	}
	for _, exposeURL := range exposeURLs {
		ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
		defer cancel() //nolint:gocritic // no leak, we just have 2 items in loop
		var headers map[string]string
		if exposeURL.auth {
			headers = s.bearerAuthHeader(ctx)
		}
		res, code, err := utils.RetryGetRequest[[]*entities.GatewayInfo](ctx, exposeURL.url, headers)
		if code == http.StatusOK && res != nil && len(*res) > 0 {
			return *res, nil
		}
		s.log.Error("failed to get gateway peers from url", fmt.Errorf("status code: %d, error: %w", code, err))
	}
	return nil, fmt.Errorf("failed to expose all peers from bootstrap server")
}

// bearerAuthHeader returns an Authorization header for centralized HTTP calls
func (s *Service) bearerAuthHeader(ctx context.Context) map[string]string {
	tok, err := s.authMgr.ServicesToken(ctx)
	if err != nil || tok == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + tok}
}
