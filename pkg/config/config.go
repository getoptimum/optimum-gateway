package config

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/getoptimum/optimum-common/pkg/chain"
	commonconfig "github.com/getoptimum/optimum-common/pkg/config"
	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-common/pkg/version"
)

const (
	DefaultMaxMessageSize           int64   = 1024 * 1024 // 1MB
	DefaultRandomMessageSize        uint32  = 512
	DefaultShardFactor              uint32  = 4
	DefaultPublisherShardMultiplier float64 = 1.2
	DefaultForwardShardThreshold    float64 = 0.75
	DefaultMeshDegreeTarget         int64   = 6
	DefaultMeshDegreeMin            int64   = 4
	DefaultMeshDegreeMax            int64   = 12
	DefaultAggregationIntervalMs    int64   = 25
	maxAggregationIntervalMs        int64   = 600000 // 10 minutes
	DefaultAttestationSyncChunkSize int     = 64
	DefaultAttestationMaxSlotAge    uint64  = 0
)

// BuildVersion is injected at build time on tagged releases via -ldflags.
// Go refuses to stamp v2+ tags onto an unversioned module path, so release builds
// pass the git tag here while untagged/dev builds fall back to optimum-common.
var BuildVersion string

// GetVersion returns the normalized build version, preferring BuildVersion when set.
func GetVersion() string {
	if v := strings.TrimSpace(BuildVersion); v != "" {
		return version.DeriveVersion(v)
	}
	return version.GetVersion()
}

// dynamicConfigFetchTimeout is how long startup waits for the first dynamic-config row.
var dynamicConfigFetchTimeout = 30 * time.Second

// AppConfig holds all the configuration for the gateway service
type AppConfig struct {
	Version     string `yaml:"version"`
	CommitHash  string `yaml:"commit_hash"`
	EnablePProf bool   `yaml:"enable_pprof" env:"OPT_ENABLE_PPROF" default:"false"`
	PProfAddr   string `yaml:"pprof_addr" env:"OPT_PPROF_ADDR" default:"127.0.0.1:6060"`
	// mump2p trace-event categories consumed in-process for analysis (see handleMumP2PTrace).
	// All default false. TraceRPC is a high-frequency firehose — enable only for deep debugging.
	TraceMesh             bool     `yaml:"trace_mesh" env:"OPT_TRACE_MESH" default:"false"`
	TraceRPC              bool     `yaml:"trace_rpc" env:"OPT_TRACE_RPC" default:"false"`
	TraceShard            bool     `yaml:"trace_shard" env:"OPT_TRACE_SHARD" default:"false"`
	LogLevel              string   `yaml:"log_level" env:"OPT_LOG_LEVEL" default:"debug"`
	IdentityLibP2PDir     string   `yaml:"identity_libp2p_dir" env:"OPT_IDENTITY_LIBP2P_DIR" default:"/tmp/libp2p"`
	IdentityMumP2PDir     string   `yaml:"identity_mump2p_dir" env:"OPT_IDENTITY_MUMP2P_DIR" default:"/tmp/mump2p"`
	AgentLibP2PPort       int      `yaml:"agent_lib_p2p_port" env:"OPT_AGENT_LIB_P2P_PORT" default:"33212"`
	AgentMumP2PPort       int      `yaml:"agent_mump2p_port" env:"OPT_AGENT_MUMP2P_PORT" default:"33213"`
	MumP2PAnnounceIP      string   `yaml:"agent_mump2p_announce_ip" env:"OPT_AGENT_MUMP2P_ANNOUNCE_IP"`                   // overrides the autodetected mesh IP, e.g. a load balancer dedicated to this gateway
	MumP2PAnnouncePort    int      `yaml:"agent_mump2p_announce_port" env:"OPT_AGENT_MUMP2P_ANNOUNCE_PORT" default:"0"`   // 0 announces agent_mump2p_port
	MumP2PNotDialable     bool     `yaml:"agent_mump2p_not_dialable" env:"OPT_AGENT_MUMP2P_NOT_DIALABLE" default:"false"` // register, but do not announce an address other gateways can dial
	DirectCLPeers         []string `yaml:"direct_cl_peers" env:"OPT_DIRECT_CL_PEERS"`
	AllowNonDirectCLPeers bool     `yaml:"allow_non_direct_cl_peers" env:"OPT_ALLOW_NON_DIRECT_CL_PEERS" default:"false"`
	TelemetryEnable       bool     `yaml:"telemetry_enable" env:"OPT_ENABLE_TELEMETRY" default:"false"`
	TelemetryPort         int      `yaml:"telemetry_port" env:"OPT_TELEMETRY_PORT" default:"48123"`
	TelemetryAddr         string   `yaml:"telemetry_addr" env:"OPT_TELEMETRY_ADDR" default:""` // empty binds all IPv4 interfaces; use 127.0.0.1 under host networking
	TelemetryNamespace    string   `yaml:"telemetry_namespace" env:"OPT_TELEMETRY_NAMESPACE" default:"mump2p"`
	TelemetrySubsystem    string   `yaml:"telemetry_subsystem" env:"OPT_TELEMETRY_SUBSYSTEM" default:"gateway"`
	GatewayClusterID      string   `yaml:"gateway_cluster_id" env:"OPT_GATEWAY_CLUSTER_ID"`
	AggregationIntervalMs int64    `yaml:"aggregation_interval_ms" env:"OPT_AGGREGATION_INTERVAL_MS" default:"25"`
	PropagationEnabledRaw bool     `yaml:"propagation_enabled" env:"OPT_PROPAGATION_ENABLED" default:"true"`
	RemoteBootstrapURL    string   `yaml:"remote_bootstrap_url" env:"OPT_REMOTE_BOOTSTRAP_URL" default:"https://bootstrap.getoptimum.io"`
	//
	// AUTH Related Configs and dynamic values.
	//
	// Auth service that mints gateway JWTs (POST {url}/api/v1/auth/token) and
	// hosts the JWKS used to verify peer JWTs (GET {issuer}/.well-known/jwks.json).
	RemoteAuthURL string `yaml:"remote_auth_url"    env:"OPT_REMOTE_AUTH_URL"    default:"https://auth.getoptimum.io"`
	APIKey        string `yaml:"api_key"            env:"OPT_API_KEY"            default:""`
	// JoinKey is the org-wide ojk_ enrollment credential: the gateway registers its
	// own keypair once and mints with a client assertion thereafter, so there is no
	// per-host secret to distribute. Mutually exclusive with APIKey.
	JoinKey string `yaml:"join_key" env:"OPT_JOIN_KEY" default:""`
	// EnrollCredDir holds the enrollment credential. Empty means IdentityMumP2PDir.
	// MUST be persistent: losing it means a new keypair, a new enrollment, and a
	// burnt join-key use.
	EnrollCredDir          string `yaml:"enroll_cred_dir" env:"OPT_ENROLL_CRED_DIR" default:""`
	JWKSCachePath          string `yaml:"jwks_cache_path"            env:"OPT_JWKS_CACHE_PATH"            default:"/gateway/cache/jwks.json"`
	JWKSRefreshIntervalSec int    `yaml:"jwks_refresh_interval_sec"  env:"OPT_JWKS_REFRESH_INTERVAL_SEC"  default:"3600"`
	// GatewayID is JWT-sourced in production — InitRuntime overwrites this
	// field with the `sub` claim once the auth manager has minted. Yaml /
	// env values are only used in dev mode (OPT_ENABLE_AUTH=false); a yaml
	// or OPT_GATEWAY_ID value in a prod-auth setup is silently replaced by
	// the JWT subject at boot.
	// It is no longer inert under join_key: EnrollmentLabel reads it before the
	// mint, and that label is unique per org, so it must be unique per host.
	GatewayID string `yaml:"gateway_id" env:"OPT_GATEWAY_ID" default:"dev-gateway"`
	// Chain is the dev-mode chain (hoodi, mainnet, or a numeric id). InitRuntime
	// uses it only when the JWT chain_id claim is empty. A prod boot passes the
	// claim, and this value is ignored.
	Chain string `yaml:"chain" env:"OPT_DEV_CHAIN" default:""`
	// GatewayType is JWT-sourced — InitRuntime sets it from the `type` claim
	// (hermes|partner|relay) once the auth manager has minted. Empty in dev
	// mode (OPT_ENABLE_AUTH=false), where there is no minted claim. Used as
	// the `paired_with` label on app_build_info metrics.
	GatewayType string `yaml:"-"`
	// OrgID is JWT-sourced — InitRuntime sets it from the `org_id` claim
	// once the auth manager has minted. Empty in dev mode (OPT_ENABLE_AUTH=false).
	OrgID string `yaml:"-"`
	// MetaLabels are services-token gateway metadata (#74) added as metric labels.
	MetaLabels map[string]string `yaml:"-"`
	// EnableAuth gates the gateway-side JWT mint + verify + Bearer-on-outbound
	// pipeline. Default true (prod). Set OPT_ENABLE_AUTH=false ALONGSIDE
	// bootstrap's OPT_ENABLE_AUTH=false for local stacks running without a
	// real billing/auth service. Must not be disabled in production — the
	// gateway logs a loud startup warning when off.
	EnableAuth bool `yaml:"enable_auth" env:"OPT_ENABLE_AUTH" default:"true"`

	// Consumer block-stream (ADR-0011): opt-in read-only fan-out of decoded
	// beacon blocks over WebSocket/gRPC, off by default.
	StreamEnable bool `yaml:"stream_enable" env:"OPT_STREAM_ENABLE" default:"false"`
	// StreamOnly skips the CL host and ingest: no CL connection, never publishes
	// into the mesh. Requires stream_enable.
	StreamOnly bool `yaml:"stream_only" env:"OPT_STREAM_ONLY" default:"false"`
	// StreamPublishEnable opens the push listener stream_publish_grpc_addr (see Validate for the requirements).
	StreamPublishEnable bool `yaml:"stream_publish_enable" env:"OPT_STREAM_PUBLISH_ENABLE" default:"false"`
	// StreamPublishGRPCAddr is the loopback gRPC push listener, opened only when
	// stream_publish_enable is on. It is separate so the public stream_grpc_addr
	// keeps a small receive limit.
	StreamPublishGRPCAddr string `yaml:"stream_publish_grpc_addr" env:"OPT_STREAM_PUBLISH_GRPC_ADDR" default:"127.0.0.1:9602"`
	// StreamPublishNoAuth lets the loopback push listener take pushes with no token (prototypes on our own
	// hosts only: anything local can then push). The public listeners still require auth.
	StreamPublishNoAuth bool `yaml:"stream_publish_no_auth" env:"OPT_STREAM_PUBLISH_NO_AUTH" default:"false"`
	// Both listeners default to loopback, matching pprof_addr: exposing a
	// consumer feed on every interface should be a deliberate act, not what
	// happens when someone flips stream_enable. Binding beyond loopback puts
	// the consumer JWT and the gateway's timing claims on the wire, so it
	// requires TLS in front.
	StreamAddr           string `yaml:"stream_addr" env:"OPT_STREAM_ADDR" default:"127.0.0.1:9600"`
	StreamGRPCAddr       string `yaml:"stream_grpc_addr" env:"OPT_STREAM_GRPC_ADDR" default:"127.0.0.1:9601"`
	StreamRequireAuth    bool   `yaml:"stream_require_auth" env:"OPT_STREAM_REQUIRE_AUTH" default:"true"`
	StreamMaxConns       int    `yaml:"stream_max_conns" env:"OPT_STREAM_MAX_CONNS" default:"256"`
	StreamMaxConnsPerSub int    `yaml:"stream_max_conns_per_sub" env:"OPT_STREAM_MAX_CONNS_PER_SUB" default:"8"`
	StreamBufferSize     int    `yaml:"stream_buffer_size" env:"OPT_STREAM_BUFFER_SIZE" default:"64"`

	// StreamHeartbeatIntervalSec paces the in-band liveness frame. Nothing
	// below the transport reveals a feed that has gone quiet: the connection
	// stays healthy on PINGs while no blocks arrive, so without this a stalled
	// ingest is indistinguishable from a quiet chain. 0 disables it.
	StreamHeartbeatIntervalSec int `yaml:"stream_heartbeat_interval_sec" env:"OPT_STREAM_HEARTBEAT_INTERVAL_SEC" default:"20"`
	// StreamKeepaliveMinTimeSec is the shortest client ping interval accepted.
	// It must stay below the interval consumers are told to use, or they are
	// GOAWAY'd for too_many_pings.
	StreamKeepaliveMinTimeSec int `yaml:"stream_keepalive_min_time_sec" env:"OPT_STREAM_KEEPALIVE_MIN_TIME_SEC" default:"20"`
	// StreamReauthIntervalSec paces re-verification of the token the
	// connection last presented.
	StreamReauthIntervalSec int `yaml:"stream_reauth_interval_sec" env:"OPT_STREAM_REAUTH_INTERVAL_SEC" default:"60"`

	RemotePushEnable   bool   `yaml:"remote_push_enable" env:"OPT_REMOTE_PUSH_ENABLE" default:"false"`
	RemotePushMimirURL string `yaml:"remote_push_mimir_url" env:"OPT_REMOTE_PUSH_MIMIR_URL" default:"https://v2-mimir.getoptimum.io"`
	RemotePushLokiURL  string `yaml:"remote_push_loki_url" env:"OPT_REMOTE_PUSH_LOKI_URL" default:"https://v2-loki.getoptimum.io"`
	// RemotePushWALDir is the base dir for prometheus agent + remote-write WAL.
	RemotePushWALDir string `yaml:"remote_push_wal_dir" env:"OPT_REMOTE_PUSH_WAL_DIR" default:"/gateway/storage/wal"`

	rotator               *commonconfig.Rotator
	dcReady               chan struct{}
	dcOnce                sync.Once
	dcErr                 error
	startedOpt            atomic.Pointer[commonentities.OptimumConfig]
	propagationEnabled    atomic.Bool
	skipMessageFromSelf   atomic.Bool
	aggregationIntervalMs atomic.Int64
	logger                logger.AppLogger
}

func LoadConfig(confFile string) (*AppConfig, error) {
	// explicit flag (--config)
	options := make([]commonconfig.Option, 0, 1)
	if confFile != "" {
		options = append(options, commonconfig.WithYAML(confFile))
	}

	var cfg AppConfig
	if err := commonconfig.Load(&cfg, options...); err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	cfg.Version = GetVersion()
	cfg.CommitHash = version.GetCommitHash()
	cfg.InitDerived()

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("failed to validate config: %w", err)
	}
	return &cfg, nil
}

// InitRuntime finishes the boot of AppConfig once the gateway knows its
// JWT-derived identity: chainStr is the `chain_id` claim (or OPT_DEV_CHAIN
// in dev mode); gatewayID is the `sub` claim (or the yaml/OPT_GATEWAY_ID
// fallback in dev mode); gatewayType is the `type` claim (empty in dev mode).
// Empty values are ignored so the yaml/env defaults stay in place.
// servicesToken is read on every dynamic-config poll. A non-empty token
// selects the authenticated route. Nil, or a token that is empty, stays on
// the fleet route. An error skips that poll and leaves the current config
// in place; it does not fall back to the fleet route.
func (c *AppConfig) InitRuntime(ctx context.Context, log logger.AppLogger, chainStr, gatewayID, gatewayType, orgID string, servicesToken func(context.Context) (string, error)) error {
	if strings.TrimSpace(chainStr) == "" {
		chainStr = c.Chain
	}
	ch, err := chain.ChainFromString(chainStr)
	if err != nil {
		return fmt.Errorf("error parse chain from string: %w", err)
	}

	// Empty values are ignored so the yaml/env defaults (dev mode / pre-mint) stay in place.
	if gatewayID != "" {
		c.GatewayID = gatewayID
	}
	if gatewayType != "" {
		c.GatewayType = gatewayType
	}
	if orgID != "" {
		c.OrgID = orgID
	}
	// "gateway-" prefix differentiates this service in dynamic-config / monitoring (e.g. gateway-v0.0.1-rc11).
	bootstrapURL := strings.TrimSpace(c.RemoteBootstrapURL)
	if bootstrapURL != "" && !strings.HasPrefix(bootstrapURL, "http://") && !strings.HasPrefix(bootstrapURL, "https://") {
		bootstrapURL = "https://" + bootstrapURL
	}
	c.dcReady = make(chan struct{})
	c.dcErr = nil
	c.dcOnce = sync.Once{}
	wantVersion := "gateway-" + c.Version
	c.rotator = commonconfig.NewConfigRotator(ctx,
		log,
		&commonentities.OptimumConfig{
			MaxMessageSize:           DefaultMaxMessageSize,
			RandomMessageSize:        DefaultRandomMessageSize,
			ShardFactor:              DefaultShardFactor,
			PublisherShardMultiplier: DefaultPublisherShardMultiplier,
			ForwardShardThreshold:    DefaultForwardShardThreshold,
		},
		ch.String(),
		c.GatewayClusterID,
		func(dc *commonentities.DynamicConfig) {
			c.propagationEnabled.Store(dc.PropagationEnabled)
			c.skipMessageFromSelf.Store(dc.ExcludeSelfMessages)
			c.dcOnce.Do(func() {
				if dc.ServiceVersion != wantVersion {
					c.dcErr = fmt.Errorf("dynamic config service_version %q, want %q", dc.ServiceVersion, wantVersion)
				}
				close(c.dcReady)
			})
		},
		commonconfig.WithServiceVersion(wantVersion),
		commonconfig.WithBootstrapBaseURL(bootstrapURL),
		commonconfig.WithAuthToken(servicesToken),
	)
	// Start periodic config logging goroutine (every 10 minutes).
	c.logger = log
	go c.logConfigPeriodically(ctx)
	return nil
}

// logConfigPeriodically logs the configuration state every 10 minutes
func (c *AppConfig) logConfigPeriodically(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()

	// Log immediately on startup
	c.LogConfigState()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.LogConfigState()
		}
	}
}

func (c *AppConfig) GetDCRotator() *commonconfig.Rotator {
	return c.rotator
}

// WaitDynamicConfig blocks until the first dynamic-config fetch is applied.
// The mump2p node reads mesh and coding from that row at process start.
func (c *AppConfig) WaitDynamicConfig(ctx context.Context) (*commonentities.OptimumConfig, error) {
	if c.dcReady == nil {
		return nil, fmt.Errorf("dynamic config fetch has not started")
	}
	timer := time.NewTimer(dynamicConfigFetchTimeout)
	defer timer.Stop()
	select {
	case <-c.dcReady:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, fmt.Errorf("timed out waiting for dynamic config")
	}
	if c.dcErr != nil {
		return nil, c.dcErr
	}
	cfg := c.rotator.Get()
	if cfg == nil {
		return nil, fmt.Errorf("dynamic config is empty")
	}
	// Mesh and coding are copied into the node once. Later rotations must not
	// change what self_info reports for those fields.
	c.startedOpt.Store(cfg)
	return cfg, nil
}

// StartedOptimumConfig is the dynamic config the mump2p node started with.
func (c *AppConfig) StartedOptimumConfig() *commonentities.OptimumConfig {
	return c.startedOpt.Load()
}

// InitDerived seeds atomics from yaml/env fields. Required for hand-built configs;
// unsafe after dynamic-config rotation, which owns those atomics afterwards.
func (c *AppConfig) InitDerived() {
	c.propagationEnabled.Store(c.PropagationEnabledRaw)
	c.skipMessageFromSelf.Store(true)
	c.aggregationIntervalMs.Store(c.effectiveAggregationIntervalMs())
}

// effectiveAggregationIntervalMs resolves the zero-means-default rule shared by
// InitDerived and Validate.
func (c *AppConfig) effectiveAggregationIntervalMs() int64 {
	if c.AggregationIntervalMs == 0 {
		return DefaultAggregationIntervalMs
	}
	return c.AggregationIntervalMs
}

// DefaultGatewayID is the GatewayID placeholder, not an identity: every
// unconfigured node carries it. Pinned to the struct tag by TestGatewayCredentialConfig.
const DefaultGatewayID = "dev-gateway"

// EnrollmentLabel is the label recorded against an enrolled credential, empty on the
// placeholder: labels are unique per org among live credentials, and empty is exempt.
func (c *AppConfig) EnrollmentLabel() string {
	if c.GatewayID == DefaultGatewayID {
		return ""
	}
	return c.GatewayID
}

// EnrollmentDir resolves where the enrollment credential lives, defaulting to the
// mump2p identity directory the credential's peer_id comes from.
func (c *AppConfig) EnrollmentDir() string {
	if c.EnrollCredDir != "" {
		return c.EnrollCredDir
	}
	return c.IdentityMumP2PDir
}

// Validate ensures the AppConfig has valid and complete values
func (c *AppConfig) Validate() error {
	if c.IdentityLibP2PDir == "" {
		return fmt.Errorf("OPT_IDENTITY_LIBP2P_DIR is required")
	}
	if err := os.MkdirAll(c.IdentityLibP2PDir, 0o750); err != nil {
		return fmt.Errorf("failed to create identity directory %s: %w", c.IdentityLibP2PDir, err)
	}
	if c.IdentityMumP2PDir == "" {
		return fmt.Errorf("OPT_IDENTITY_MUMP2P_DIR is required")
	}
	if err := os.MkdirAll(c.IdentityMumP2PDir, 0o750); err != nil {
		return fmt.Errorf("failed to create identity directory %s: %w", c.IdentityMumP2PDir, err)
	}
	if c.AgentLibP2PPort <= 0 || c.AgentLibP2PPort > 65535 {
		return fmt.Errorf("OPT_AGENT_LIB_P2P_PORT must be between 1 and 65535")
	}
	if c.AgentMumP2PPort <= 0 || c.AgentMumP2PPort > 65535 {
		return fmt.Errorf("OPT_AGENT_MUMP2P_PORT must be between 1 and 65535")
	}
	if c.MumP2PAnnounceIP != "" {
		if ip := net.ParseIP(c.MumP2PAnnounceIP); ip == nil || !ip.IsGlobalUnicast() {
			return fmt.Errorf("OPT_AGENT_MUMP2P_ANNOUNCE_IP must be a global or private unicast IP (not loopback, link-local, multicast or unspecified), got %q", c.MumP2PAnnounceIP)
		}
	}
	if c.MumP2PAnnouncePort < 0 || c.MumP2PAnnouncePort > 65535 {
		return fmt.Errorf("OPT_AGENT_MUMP2P_ANNOUNCE_PORT must be between 0 and 65535")
	}
	if c.MumP2PAnnouncePort != 0 && c.MumP2PAnnounceIP == "" {
		return fmt.Errorf("OPT_AGENT_MUMP2P_ANNOUNCE_PORT requires OPT_AGENT_MUMP2P_ANNOUNCE_IP")
	}
	if c.MumP2PNotDialable && (c.MumP2PAnnounceIP != "" || c.MumP2PAnnouncePort != 0) {
		return fmt.Errorf("OPT_AGENT_MUMP2P_NOT_DIALABLE cannot be combined with OPT_AGENT_MUMP2P_ANNOUNCE_IP")
	}
	if c.TelemetryPort <= 0 || c.TelemetryPort > 65535 {
		return fmt.Errorf("OPT_TELEMETRY_PORT must be between 1 and 65535")
	}
	if host := c.telemetryHost(); host != "" && net.ParseIP(host) == nil {
		return fmt.Errorf("OPT_TELEMETRY_ADDR (telemetry_addr) must be an IP address or localhost without a port, got %q", c.TelemetryAddr)
	}
	if c.EnablePProf {
		addr := strings.TrimSpace(c.PProfAddr)
		if addr == "" {
			return fmt.Errorf("pprof_addr is required when enable_pprof is true")
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("invalid pprof_addr %q: %w", addr, err)
		}
		_ = ln.Close()
	}
	if c.GatewayClusterID == "" {
		return fmt.Errorf("OPT_GATEWAY_CLUSTER_ID is required")
	}
	if c.APIKey != "" && c.JoinKey != "" {
		return fmt.Errorf("api_key and join_key are mutually exclusive: set one (join_key self-enrolls, api_key is the legacy per-host secret)")
	}
	if c.JoinKey != "" {
		if err := os.MkdirAll(c.EnrollmentDir(), 0o750); err != nil {
			return fmt.Errorf("failed to create enrollment credential directory %s: %w", c.EnrollmentDir(), err)
		}
	}

	if c.StreamEnable {
		if err := validateStreamListener("stream_addr", c.StreamAddr, c.StreamRequireAuth); err != nil {
			return err
		}
		if err := validateStreamListener("stream_grpc_addr", c.StreamGRPCAddr, c.StreamRequireAuth); err != nil {
			return err
		}
		if strings.TrimSpace(c.StreamAddr) == strings.TrimSpace(c.StreamGRPCAddr) {
			return fmt.Errorf("stream_addr and stream_grpc_addr must differ, got %q", c.StreamAddr)
		}
		if c.StreamMaxConns <= 0 {
			return fmt.Errorf("stream_max_conns must be > 0")
		}
		if c.StreamMaxConnsPerSub <= 0 {
			return fmt.Errorf("stream_max_conns_per_sub must be > 0")
		}
		if c.StreamBufferSize <= 0 {
			return fmt.Errorf("stream_buffer_size must be > 0")
		}
		if c.StreamHeartbeatIntervalSec < 0 {
			return fmt.Errorf("stream_heartbeat_interval_sec must be >= 0 (0 disables)")
		}
		if c.StreamKeepaliveMinTimeSec <= 0 {
			return fmt.Errorf("stream_keepalive_min_time_sec must be > 0")
		}
		if c.StreamReauthIntervalSec <= 0 {
			return fmt.Errorf("stream_reauth_interval_sec must be > 0")
		}
	}
	if c.StreamOnly && !c.StreamEnable {
		return fmt.Errorf("stream_only requires stream_enable")
	}
	if c.StreamPublishEnable {
		if !c.StreamEnable {
			return fmt.Errorf("stream_publish_enable requires stream_enable")
		}
		if !c.StreamRequireAuth {
			return fmt.Errorf("stream_publish_enable requires stream_require_auth=true")
		}
		if c.StreamOnly {
			return fmt.Errorf("stream_publish_enable cannot be used with stream_only (push targets the CL, which stream_only skips); set stream_only: false")
		}
		// Push tokens travel over plaintext gRPC, so they must stay on loopback.
		// An IP literal only: a hostname such as localhost can resolve elsewhere.
		pa := strings.TrimSpace(c.StreamPublishGRPCAddr)
		ap, err := netip.ParseAddrPort(pa)
		if err != nil || !ap.Addr().IsLoopback() || ap.Port() == 0 {
			return fmt.Errorf("stream_publish_enable requires a loopback IP stream_publish_grpc_addr with a non-zero port, got %q", c.StreamPublishGRPCAddr)
		}
		// Compare bind endpoints, not strings: [::1] and [0:0:0:0:0:0:0:1] are one
		// address, and a wildcard on the same port takes the loopback one too.
		collides := func(addr string) bool {
			s := strings.TrimSpace(addr)
			if strings.HasPrefix(s, ":") {
				s = "0.0.0.0" + s // ":port" binds every address
			}
			o, err := netip.ParseAddrPort(s)
			if err != nil {
				return s == pa
			}
			return o.Port() == ap.Port() && (o.Addr().IsUnspecified() || o.Addr().Unmap() == ap.Addr().Unmap())
		}
		if collides(c.StreamAddr) {
			return fmt.Errorf("stream_publish_grpc_addr and stream_addr must differ, got %q", c.StreamPublishGRPCAddr)
		}
		if collides(c.StreamGRPCAddr) {
			return fmt.Errorf("stream_publish_grpc_addr and stream_grpc_addr must differ, got %q", c.StreamPublishGRPCAddr)
		}
	}

	if c.AggregationIntervalMs < 0 {
		return fmt.Errorf("aggregation_interval_ms must be non-negative")
	}
	if c.effectiveAggregationIntervalMs() > maxAggregationIntervalMs {
		return fmt.Errorf("aggregation_interval_ms must be <= %d", maxAggregationIntervalMs)
	}

	return nil
}

// validateStreamListener enforces the ADR-0011 exposure rule: auth may be
// disabled only on a loopback bind.
func validateStreamListener(field, addr string, requireAuth bool) error {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("invalid %s %q: %w", field, addr, err)
	}
	if p, perr := strconv.Atoi(port); perr != nil || p <= 0 || p > 65535 {
		return fmt.Errorf("invalid %s %q: port must be between 1 and 65535", field, addr)
	}
	if !requireAuth && !isLoopbackHost(host) {
		return fmt.Errorf("%s=%q requires stream_require_auth=true (auth may be disabled only on a loopback bind)", field, addr)
	}
	return nil
}

// isLoopbackHost treats an empty host (binds all interfaces) as non-loopback.
func isLoopbackHost(host string) bool {
	switch host {
	case "":
		return false
	case "localhost":
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// telemetryHost pins localhost to 127.0.0.1 so the bind never depends on
// how a host or image resolves it.
func (c *AppConfig) telemetryHost() string {
	host := strings.TrimSpace(c.TelemetryAddr)
	if strings.EqualFold(host, "localhost") {
		return "127.0.0.1"
	}
	return host
}

func (c *AppConfig) telemetryHostPort(host string) string {
	return net.JoinHostPort(host, strconv.Itoa(c.TelemetryPort))
}

// TelemetryListenAddr is the host:port the telemetry server binds.
func (c *AppConfig) TelemetryListenAddr() string {
	return c.telemetryHostPort(c.telemetryHost())
}

// TelemetryListenNetwork keeps the empty default IPv4-only, as Fiber's tcp4
// default does, while "::" binds dual-stack and other IPv6 literals bind IPv6.
func (c *AppConfig) TelemetryListenNetwork() string {
	ip := net.ParseIP(c.telemetryHost())
	switch {
	case ip == nil || ip.To4() != nil:
		return "tcp4"
	case ip.IsUnspecified():
		return "tcp"
	default:
		return "tcp6"
	}
}

// TelemetryInstance is the stable Prometheus instance label.
func (c *AppConfig) TelemetryInstance() string {
	return c.telemetryHostPort("127.0.0.1")
}

// TelemetryLocalTarget is the host:port the in-process self-scrape dials.
func (c *AppConfig) TelemetryLocalTarget() string {
	host := c.telemetryHost()
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		return c.TelemetryInstance()
	}
	return c.telemetryHostPort(host)
}

func (c *AppConfig) PropagationEnabled() bool {
	return c.propagationEnabled.Load()
}

func (c *AppConfig) GetSkipMessagesFromSelf() bool {
	return c.skipMessageFromSelf.Load()
}

func (c *AppConfig) GetAggregationInterval() time.Duration {
	return time.Duration(c.aggregationIntervalMs.Load()) * time.Millisecond
}

// GetAttestationMaxSlotAge returns the maximum slot age (in slots) of
// attestations the router will forward. Currently a strict gate at 0 — only
// attestations matching the current slot pass.
func (c *AppConfig) GetAttestationMaxSlotAge() uint64 {
	return DefaultAttestationMaxSlotAge
}

// LogConfigState logs the current configuration state for debugging purposes
func (c *AppConfig) LogConfigState() {
	c.logger.Info("configuration state",
		logger.WithString("version", c.Version),
		logger.WithString("commit", c.CommitHash),
		logger.WithClusterID(c.GatewayClusterID),
		logger.WithInt("libp2p_port", c.AgentLibP2PPort),
		logger.WithInt("mump2p_port", c.AgentMumP2PPort),
		logger.WithString("mump2p_announce_ip", c.MumP2PAnnounceIP),
		logger.WithInt("mump2p_announce_port", c.MumP2PAnnouncePort),
		logger.WithBool("mump2p_not_dialable", c.MumP2PNotDialable),
		logger.WithInt("telemetry_port", c.TelemetryPort),
		logger.WithString("telemetry_listen_addr", c.TelemetryListenAddr()),
		logger.WithBool("telemetry_enable", c.TelemetryEnable),
		logger.WithBool("enable_pprof", c.EnablePProf),
		logger.WithString("pprof_addr", c.PProfAddr),
		logger.WithBool("propagation_enabled", c.PropagationEnabled()),
		logger.WithBool("skip_messages_from_self", c.GetSkipMessagesFromSelf()),
	)
	if c.rotator != nil && c.rotator.Get() != nil {
		optCfg := c.rotator.Get()
		c.logger.Info("mump2p mesh config",
			logger.WithInt64("mesh_degree_target", optCfg.MeshDegreeTarget),
			logger.WithInt64("mesh_degree_min", optCfg.MeshDegreeMin),
			logger.WithInt64("mesh_degree_max", optCfg.MeshDegreeMax),
			logger.WithUint64("shard_factor", uint64(optCfg.ShardFactor)),
			logger.WithInt64("aggregation_interval_ms", c.aggregationIntervalMs.Load()),
		)
	}
}
