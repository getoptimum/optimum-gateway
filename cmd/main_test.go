package main

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/config"
	"github.com/getoptimum/optimum-gateway/pkg/service/stream"
	streamv1 "github.com/getoptimum/optimum-gateway/pkg/service/stream/v1"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

type grantedAuth struct{}

func (grantedAuth) Authenticate(string) (stream.Identity, error) {
	return stream.Identity{Subject: "sub", CanPublish: true}, nil
}

// readOnlyAuth verifies any token but grants no publish right.
type readOnlyAuth struct{}

func (readOnlyAuth) Authenticate(string) (stream.Identity, error) {
	return stream.Identity{Subject: "sub"}, nil
}

type countingPublisher struct{ n atomic.Int32 }

func (p *countingPublisher) PublishStreamBlock([]byte) telemetry.StreamPublishOutcome {
	p.n.Add(1)
	return telemetry.StreamPublishAccepted
}

func (p *countingPublisher) PublishStreamEnvelope([]byte) telemetry.StreamPublishOutcome {
	p.n.Add(1)
	return telemetry.StreamPublishAccepted
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()
	return lis.Addr().String()
}

// openStream runs srv, subscribes to it at addr and waits until the hub holds
// wantSubs subscribers, so the stream is selected and can take a push.
func openStream(t *testing.T, srv *stream.GRPCServer, addr string, hub *streamhub.Service, wantSubs int) grpc.BidiStreamingClient[streamv1.SubscribeRequest, streamv1.BlockEvent] {
	t.Helper()
	go func() {
		if err := srv.Run(); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("run %s: %v", addr, err)
		}
	}()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	sub, err := streamv1.NewBlockStreamServiceClient(conn).Subscribe(ctx, grpc.WaitForReady(true))
	require.NoError(t, err)
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{}))
	require.Eventually(t, func() bool { return hub.SubscriberCount() == wantSubs }, 3*time.Second, 5*time.Millisecond)
	return sub
}

// TestNewStreamGRPCServers guards the publish wiring: the public listener must
// never reach the publisher, the push listener exists only when enabled, and
// the push listener has its own connection limiter.
func TestNewStreamGRPCServers(t *testing.T) {
	cfg := stream.Config{MaxConns: 10, MaxConnsPerSub: 10}
	l := logger.NewAppSLogger(logger.Debug)

	t.Run("publish off has no push server", func(t *testing.T) {
		conf := &config.AppConfig{StreamGRPCAddr: freeLoopbackAddr(t)}
		_, push := newStreamGRPCServers(conf, cfg, streamhub.New(), grantedAuth{}, &countingPublisher{}, l)
		require.Nil(t, push)
	})

	t.Run("publish on denies blocks on public and publishes on push", func(t *testing.T) {
		conf := &config.AppConfig{
			StreamGRPCAddr:        freeLoopbackAddr(t),
			StreamPublishEnable:   true,
			StreamPublishGRPCAddr: freeLoopbackAddr(t),
		}
		pub := &countingPublisher{}
		hub := streamhub.New()
		public, push := newStreamGRPCServers(conf, cfg, hub, grantedAuth{}, pub, l)
		require.NotNil(t, push)

		sub := openStream(t, public, conf.StreamGRPCAddr, hub, 1)
		require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))
		_, err := sub.Recv()
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.Zero(t, pub.n.Load())
		// The denied stream must be gone so the next subscriber count is its own.
		require.Eventually(t, func() bool { return hub.SubscriberCount() == 0 }, 3*time.Second, 5*time.Millisecond)

		sub = openStream(t, push, conf.StreamPublishGRPCAddr, hub, 1)
		require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))
		require.Eventually(t, func() bool { return pub.n.Load() == 1 }, 3*time.Second, 5*time.Millisecond)
	})

	t.Run("push needs a publish grant unless stream_publish_no_auth", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			noAuth bool
			want   int32
		}{
			{"default refuses a push without the grant", false, 0},
			{"no_auth accepts a push with no token", true, 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// given
				conf := &config.AppConfig{
					StreamGRPCAddr:        freeLoopbackAddr(t),
					StreamPublishEnable:   true,
					StreamPublishGRPCAddr: freeLoopbackAddr(t),
					StreamPublishNoAuth:   tc.noAuth,
				}
				pub := &countingPublisher{}
				hub := streamhub.New()
				_, push := newStreamGRPCServers(conf, cfg, hub, readOnlyAuth{}, pub, l)
				sub := openStream(t, push, conf.StreamPublishGRPCAddr, hub, 1)

				// when
				require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))

				// then
				if tc.want == 0 {
					_, err := sub.Recv()
					require.Equal(t, codes.PermissionDenied, status.Code(err))
				} else {
					require.Eventually(t, func() bool { return pub.n.Load() == tc.want }, 3*time.Second, 5*time.Millisecond)
				}
				require.Equal(t, tc.want, pub.n.Load())
			})
		}
	})

	t.Run("push listener has its own limiter", func(t *testing.T) {
		conf := &config.AppConfig{
			StreamGRPCAddr:        freeLoopbackAddr(t),
			StreamPublishEnable:   true,
			StreamPublishGRPCAddr: freeLoopbackAddr(t),
		}
		hub := streamhub.New()
		// Mirror main: the public limiter is the one handed in through cfg.
		oneConn := stream.Config{MaxConns: 1, MaxConnsPerSub: 1, Limiter: stream.NewConnLimiter(1, 1)}
		public, push := newStreamGRPCServers(conf, oneConn, hub, grantedAuth{}, &countingPublisher{}, l)

		openStream(t, public, conf.StreamGRPCAddr, hub, 1) // public limiter is now full
		// A shared limiter would reject this with ResourceExhausted, so the
		// subscriber count would never reach 2.
		openStream(t, push, conf.StreamPublishGRPCAddr, hub, 2)
	})
}
