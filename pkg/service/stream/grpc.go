package stream

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	streamv1 "github.com/getoptimum/optimum-gateway/pkg/service/stream/v1"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

// BlockPublisher publishes a block or an execution_payload envelope pushed by a stream client.
type BlockPublisher interface {
	PublishStreamBlock(data []byte) telemetry.StreamPublishOutcome
	PublishStreamEnvelope(data []byte) telemetry.StreamPublishOutcome
}

// GRPCServer serves the consumer block-stream over gRPC on its own listener,
// reusing the hub, authenticator, and connection caps of the WS transport.
type GRPCServer struct {
	streamv1.UnimplementedBlockStreamServiceServer
	hub       *streamhub.Service
	auth      ConsumerAuthenticator
	cfg       Config
	log       logger.AppLogger
	limiter   *ConnLimiter
	publisher BlockPublisher // nil = publish off
	grpcSrv   *grpc.Server
}

// maxConcurrentStreams bounds Subscribe streams per connection. The caps run
// after auth, so one unauthenticated socket would otherwise be unbounded.
const maxConcurrentStreams = 256

// consumerMaxRecvMsgSize bounds a client message on the public listener:
// consumers only send the subscribe request and token refreshes.
const consumerMaxRecvMsgSize = 64 << 10

// NewGRPCServer builds the consumer gRPC server. It does not start listening;
// call Run.
func NewGRPCServer(hub *streamhub.Service, auth ConsumerAuthenticator, cfg *Config, log logger.AppLogger, publisher BlockPublisher) *GRPCServer {
	conf := withDefaults(cfg)
	opts := []grpc.ServerOption{
		// Reap dead peers on the WS clock; the gRPC default is a 2h ping.
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: pingPeriod, Timeout: writeWait}),
		// The defaults, MinTime 5m and PermitWithoutStream false, GOAWAY
		// any consumer that pings usefully while this server pings at 54s.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             conf.KeepaliveMinTime,
			PermitWithoutStream: true,
		}),
		grpc.MaxConcurrentStreams(maxConcurrentStreams),
	}
	// gRPC decodes a whole message before any handler check, so the limit is
	// the only bound. Only the push listener (non-nil publisher) takes blocks;
	// the extra 64 KiB covers protobuf framing and a JWT in the same message.
	recvLimit := consumerMaxRecvMsgSize
	if publisher != nil {
		recvLimit = consensus.MaxCompressedGossipSize() + 64<<10
	}
	opts = append(opts, grpc.MaxRecvMsgSize(recvLimit))
	g := &GRPCServer{
		hub:       hub,
		auth:      auth,
		cfg:       conf,
		log:       log.With(logger.WithService("stream-grpc")),
		limiter:   conf.Limiter,
		publisher: publisher,
		grpcSrv:   grpc.NewServer(opts...),
	}
	streamv1.RegisterBlockStreamServiceServer(g.grpcSrv, g)
	return g
}

// Run serves until Stop is called; grpc.ErrServerStopped on a clean stop is
// treated as normal by the caller.
func (g *GRPCServer) Run() error {
	lis, err := net.Listen("tcp", g.cfg.Addr)
	if err != nil {
		return err
	}
	g.log.Info("starting consumer stream grpc server", logger.WithString("addr", g.cfg.Addr))
	return g.grpcSrv.Serve(lis)
}

// Stop hard-stops the server, canceling active Subscribe streams so shutdown
// does not block on long-lived consumers.
func (g *GRPCServer) Stop() { g.grpcSrv.Stop() }

// Subscribe serves the consumer block stream. The client stream carries
// refreshed tokens and, for authorized pushers, blocks; the proto carries the
// contract.
func (g *GRPCServer) Subscribe(stream grpc.BidiStreamingServer[streamv1.SubscribeRequest, streamv1.BlockEvent]) error {
	ctx := stream.Context()
	// Metadata is the only source of the first token; auth and the connection
	// caps run before reading anything from the client.
	token := metadataToken(ctx)
	id, err := g.auth.Authenticate(token)
	if err != nil {
		telemetry.RecordStreamAuthFailure()
		return status.Error(codes.Unauthenticated, "unauthorized")
	}
	release, ok := g.limiter.acquire(id.Subject)
	if !ok {
		return status.Error(codes.ResourceExhausted, "too many connections")
	}
	defer release()

	req, err := stream.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) {
			// Half-closed without selecting anything, so there is nothing to serve.
			return status.Error(codes.InvalidArgument, "no subscribe request received")
		}
		return err
	}
	if len(req.GetBlock()) > 0 || len(req.GetEnvelope()) > 0 {
		return status.Error(codes.InvalidArgument, "block or envelope is not allowed on the first message")
	}
	mode, ok := normalizeMode(req.GetMode())
	if !ok {
		return status.Error(codes.InvalidArgument, "invalid mode")
	}
	envelopes, ok := grpcTopics(req.GetTopics())
	if !ok {
		return status.Error(codes.InvalidArgument, "unsupported topics")
	}
	// Envelopes carry full transaction payloads; only the loopback push listener serves them.
	if envelopes && g.publisher == nil {
		return status.Error(codes.InvalidArgument, "execution_payload is served on the push listener only")
	}

	subscribe := g.hub.Subscribe
	if envelopes {
		subscribe = g.hub.SubscribeWithEnvelopes
	}
	sub := subscribe(g.cfg.BufferSize)
	defer sub.Close()

	// Recv blocks, so client messages are read on their own goroutine. A
	// rejected refresh or push cancels the stream with the status as the cause.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	auth := &connAuth{auth: g.auth, log: g.log, subject: id.Subject}
	auth.token.Store(&token)
	go recvLoop(stream, auth, g.publisher, cancel)

	hb, hbC := optionalTicker(g.cfg.HeartbeatInterval)
	defer stopTicker(hb)
	ra, raC := optionalTicker(g.cfg.ReauthInterval)
	defer stopTicker(ra)

	var live livenessState
	raw := mode == modeRaw
	var lastDropped uint64
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case ev, ok := <-sub.Events():
			if !ok {
				return nil
			}
			isEnvelope := ev.Kind == streamhub.KindEnvelope
			if d := sub.Dropped(); d != lastDropped {
				lastDropped = d
				lag := &streamv1.BlockEvent{Frame: &streamv1.BlockEvent_Lagged{Lagged: &streamv1.Lagged{Dropped: d}}}
				if err := stream.Send(lag); err != nil {
					return err
				}
			}
			if err := stream.Send(toProto(ev, raw)); err != nil {
				return err
			}
			if !isEnvelope { // heartbeats and the sent counter are about blocks
				live.observe(ev.Slot)
				telemetry.RecordStreamEventSent()
			}
		case <-raC:
			if auth.reverify() {
				return status.Error(codes.Unauthenticated, "token expired, refresh required")
			}
		case <-hbC:
			last, expected, silence := live.snapshot(time.Now())
			f := &streamv1.BlockEvent{Frame: &streamv1.BlockEvent_Heartbeat{Heartbeat: &streamv1.Heartbeat{
				LastSlot: last, ExpectedSlot: expected, SilenceMs: silence,
			}}}
			if err := stream.Send(f); err != nil {
				return err
			}
			telemetry.RecordStreamHeartbeatSent()
		}
	}
}

// recvLoop reads client messages until Recv fails. A half-close just ends it and
// the send loop carries on; any other error cancels the stream with that cause.
// A message may carry a refreshed token, a block, or both; the refresh is applied first.
func recvLoop(stream grpc.BidiStreamingServer[streamv1.SubscribeRequest, streamv1.BlockEvent], auth *connAuth, publisher BlockPublisher, cancel context.CancelCauseFunc) {
	for {
		m, err := stream.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				cancel(err)
			}
			return
		}
		push := len(m.GetBlock()) > 0 || len(m.GetEnvelope()) > 0
		t := m.GetToken()
		var id Identity
		if t != "" {
			var ok bool
			if id, ok = auth.refresh(t); !ok {
				if push {
					telemetry.RecordStreamPublish(telemetry.StreamPublishDenied)
				}
				cancel(status.Error(codes.Unauthenticated, "token refresh rejected"))
				return
			}
		}
		if !push {
			continue
		}
		// CanPublish comes from a fresh verification on every push: the refresh
		// above, or a re-verify of the stored token, so a revoked token or a
		// downgraded grant is caught here.
		if t == "" {
			id, err = auth.auth.Authenticate(*auth.token.Load())
		}
		if err != nil || publisher == nil || !id.CanPublish {
			denial, reason := status.Error(codes.PermissionDenied, "publish not permitted"), "token lacks publish right"
			switch {
			case err != nil:
				denial, reason = status.Error(codes.Unauthenticated, "token no longer verifies"), "token no longer verifies"
			case publisher == nil:
				reason = "publish not served on this listener"
			}
			telemetry.RecordStreamPublish(telemetry.StreamPublishDenied)
			auth.log.Error("closing consumer stream, push denied", err, logger.WithString("subject", auth.subject), logger.WithString("reason", reason))
			cancel(denial)
			return
		}
		if b := m.GetBlock(); len(b) > 0 {
			telemetry.RecordStreamPublish(publisher.PublishStreamBlock(b))
		}
		if e := m.GetEnvelope(); len(e) > 0 {
			telemetry.RecordStreamPublish(publisher.PublishStreamEnvelope(e))
		}
	}
}

func toProto(ev *streamhub.BlockEvent, raw bool) *streamv1.BlockEvent {
	if ev.Kind == streamhub.KindEnvelope {
		e := &streamv1.Envelope{
			Slot:         ev.Slot,
			SizeBytes:    ev.BlockSizeBytes,
			Topic:        ev.Topic,
			Source:       string(ev.Source),
			ReceivedAtMs: ev.ReceivedAtMs,
			GatewayId:    ev.GatewayID,
			ForkDigest:   ev.ForkDigest,
			Stale:        ev.Stale,
		}
		if raw {
			e.Raw = ev.Raw
		}
		return &streamv1.BlockEvent{Frame: &streamv1.BlockEvent_Envelope{Envelope: e}}
	}
	b := &streamv1.Block{
		Slot:           ev.Slot,
		ProposerIndex:  ev.ProposerIndex,
		ParentRoot:     ev.ParentRoot,
		StateRoot:      ev.StateRoot,
		BlockSizeBytes: ev.BlockSizeBytes,
		Topic:          ev.Topic,
		Source:         string(ev.Source),
		ReceivedAtMs:   ev.ReceivedAtMs,
		GatewayId:      ev.GatewayID,
		ForkDigest:     ev.ForkDigest,
		Stale:          ev.Stale,
	}
	if raw {
		b.Raw = ev.Raw
	}
	return &streamv1.BlockEvent{Frame: &streamv1.BlockEvent_Block{Block: b}}
}

// metadataToken reads the consumer JWT from the "authorization" gRPC metadata,
// accepting either a bare token or a "Bearer <jwt>" value.
func metadataToken(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	vals := md.Get("authorization")
	if len(vals) == 0 {
		return ""
	}
	tok := vals[0]
	if after, ok := strings.CutPrefix(tok, "Bearer "); ok {
		tok = after
	}
	return strings.TrimSpace(tok)
}
