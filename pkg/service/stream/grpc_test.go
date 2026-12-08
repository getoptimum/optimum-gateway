package stream

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	streamv1 "github.com/getoptimum/optimum-gateway/pkg/service/stream/v1"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

// newGRPCTestServer starts a GRPCServer over an in-memory bufconn and returns a
// connected client. Auth is always required; loopback no-auth is covered by WS.
func newGRPCTestServer(t *testing.T, cfg *Config) (client streamv1.BlockStreamServiceClient, srv *GRPCServer, hub *streamhub.Service, rig *test_utils.AuthTestRig) {
	t.Helper()
	var authenticator ConsumerAuthenticator
	authenticator, rig = testAuth(t, true)
	client, srv, hub = newGRPCTestServerWithAuth(t, cfg, authenticator)
	return client, srv, hub, rig
}

// newGRPCTestServerWithAuth is the same rig with a caller-supplied
// authenticator: no real token can start verifying and then stop, quickly.
func newGRPCTestServerWithAuth(t *testing.T, cfg *Config, authenticator ConsumerAuthenticator) (streamv1.BlockStreamServiceClient, *GRPCServer, *streamhub.Service) {
	t.Helper()
	return newGRPCTestServerWithPublisher(t, cfg, authenticator, nil)
}

// newGRPCTestServerWithPublisher is the same rig with a block publisher.
func newGRPCTestServerWithPublisher(t *testing.T, cfg *Config, authenticator ConsumerAuthenticator, publisher BlockPublisher) (streamv1.BlockStreamServiceClient, *GRPCServer, *streamhub.Service) {
	t.Helper()
	hub := streamhub.New()
	srv := NewGRPCServer(hub, authenticator, cfg, logger.NewAppSLogger(logger.Debug), publisher)

	initTestMetrics(t) // before any handler runs
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.grpcSrv.Serve(lis) }()
	t.Cleanup(srv.grpcSrv.GracefulStop) // waits for handlers; conn.Close runs first (LIFO)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return streamv1.NewBlockStreamServiceClient(conn), srv, hub
}

func authCtx(t *testing.T, rig *test_utils.AuthTestRig, subject string) context.Context {
	t.Helper()
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+streamToken(t, rig, subject))
}

// subscribeGRPC opens the bidi stream and sends the selection message. A bidi
// Subscribe returns without waiting, so rejections surface on the first Recv.
func subscribeGRPC(ctx context.Context, t *testing.T, client streamv1.BlockStreamServiceClient, req *streamv1.SubscribeRequest) grpc.BidiStreamingClient[streamv1.SubscribeRequest, streamv1.BlockEvent] {
	t.Helper()
	sub, err := client.Subscribe(ctx)
	require.NoError(t, err)
	require.NoError(t, sub.Send(req))
	return sub
}

func TestGRPC_RejectsWithoutToken(t *testing.T) {
	client, _, hub, _ := newGRPCTestServer(t, &Config{})

	// The client never sends, so a server that read first would block.
	sub, err := client.Subscribe(ctxDeadline(t))
	require.NoError(t, err)
	_, err = sub.Recv()
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Zero(t, hub.SubscriberCount(), "rejected consumer must not create a subscriber")
}

// TestGRPC_FirstMessageTokenIsIgnored: a bad token in the first message does not end a stream authenticated by metadata.
func TestGRPC_FirstMessageTokenIsIgnored(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{})

	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Token: "not-a-jwt", Mode: "metadata"})
	waitSubscribed(t, hub, 1)
	hub.Emit(sampleEvent())
	_, err := sub.Recv()
	require.NoError(t, err)
}

func TestGRPC_InvalidModeWithValidToken(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{})

	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Mode: "bogus"})
	_, err := sub.Recv()
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Zero(t, hub.SubscriberCount())
}

func TestGRPC_BlockOnFirstMessageIsRejectedUncounted(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{})
	before := streamPublishTotal(t)

	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Mode: "metadata", Block: []byte{1}})
	_, err := sub.Recv()
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Zero(t, hub.SubscriberCount())
	require.Equal(t, before, streamPublishTotal(t))
}

func TestGRPC_DeliversFraming(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mode      string
		expectRaw bool
	}{
		{"metadata omits raw", "metadata", false},
		{"raw includes bytes", "raw", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _, hub, rig := newGRPCTestServer(t, &Config{})
			sub := subscribeGRPC(authCtx(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Mode: tc.mode})

			waitSubscribed(t, hub, 1)
			hub.Emit(sampleEvent())

			ev, err := sub.Recv()
			require.NoError(t, err)
			require.Nil(t, ev.GetLagged(), "a block frame carries no lagged signal")
			require.EqualValues(t, 42, ev.GetBlock().GetSlot())
			if tc.expectRaw {
				require.Equal(t, []byte("ssz-snappy-bytes"), ev.GetBlock().GetRaw())
			} else {
				require.Empty(t, ev.GetBlock().GetRaw())
			}
		})
	}
}

func TestGRPC_LaggedOnOverflow(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{BufferSize: 1})
	// Above the loop deadline below, so a blocked Recv fails instead of hanging.
	ctx, cancel := context.WithTimeout(authCtx(t, rig, "sub-1"), 5*time.Second)
	defer cancel()
	sub := subscribeGRPC(ctx, t, client, &streamv1.SubscribeRequest{})

	waitSubscribed(t, hub, 1)
	for range 3000 {
		hub.Emit(sampleEvent())
	}

	var sawLagged bool
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !sawLagged {
		ev, rerr := sub.Recv()
		require.NoError(t, rerr)
		if lag := ev.GetLagged(); lag != nil {
			require.Positive(t, lag.GetDropped())
			sawLagged = true
		}
	}
	require.True(t, sawLagged, "a lagged frame must be sent after overflow")
}

func TestGRPC_GlobalCapRejects(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{MaxConns: 1})

	first := subscribeGRPC(authCtx(t, rig, "sub-a"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	second := subscribeGRPC(authCtx(t, rig, "sub-b"), t, client, &streamv1.SubscribeRequest{})
	_, err := second.Recv()
	require.Equal(t, codes.ResourceExhausted, status.Code(err))

	_ = first // keep the first stream open for the duration of the assertion
}

func TestGRPC_CleanupOnCancel(t *testing.T) {
	client, srv, hub, rig := newGRPCTestServer(t, &Config{})
	ctx, cancel := context.WithCancel(authCtx(t, rig, "sub-1"))
	subscribeGRPC(ctx, t, client, &streamv1.SubscribeRequest{})

	waitSubscribed(t, hub, 1)
	cancel()

	// Cancel must unwind the handler, closing the subscriber (drop-counter entry
	// included) and releasing the cap slot, so nothing leaks.
	waitSubscribed(t, hub, 0)
	require.Eventually(t, func() bool {
		srv.limiter.mu.Lock()
		defer srv.limiter.mu.Unlock()
		return srv.limiter.conns == 0 && len(srv.limiter.perSub) == 0
	}, 2*time.Second, 10*time.Millisecond)
}

// authCtxDeadline is authCtx with a deadline: a loop deadline does not run
// while Recv blocks, so a frame that never arrives would hang the test.
func authCtxDeadline(t *testing.T, rig *test_utils.AuthTestRig, subject string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(authCtx(t, rig, subject), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// ctxDeadline bounds a stream that needs no token, for the same reason as
// authCtxDeadline.
func ctxDeadline(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// recvUntil returns the first frame satisfying want, so a test can assert on a
// frame type without depending on how many blocks or heartbeats precede it.
func recvUntil(t *testing.T, sub grpc.BidiStreamingClient[streamv1.SubscribeRequest, streamv1.BlockEvent], want func(*streamv1.BlockEvent) bool) *streamv1.BlockEvent {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ev, err := sub.Recv()
		require.NoError(t, err)
		if want(ev) {
			return ev
		}
	}
	t.Fatal("no matching frame before deadline")
	return nil
}

func TestGRPC_HeartbeatDuringSilence(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{HeartbeatInterval: 20 * time.Millisecond})
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	// No block is ever emitted: this is exactly the starvation the frame exists
	// to make visible, and the only case where nothing else would arrive.
	hb := recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetHeartbeat() != nil }).GetHeartbeat()
	require.Zero(t, hb.GetLastSlot(), "no block has been delivered yet")
	require.Zero(t, hb.GetSilenceMs(), "silence is unmeasurable before the first block")
	require.Positive(t, hb.GetExpectedSlot(), "expected_slot comes from the wall clock, not the feed")
}

func TestGRPC_HeartbeatReportsLastDeliveredSlot(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{HeartbeatInterval: 20 * time.Millisecond})
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)
	hub.Emit(sampleEvent())

	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }))
	// Wait for measurable silence: a heartbeat in the same millisecond reports
	// 0, and so would a regression that set lastSlot without lastBlock.
	hb := recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool {
		return ev.GetHeartbeat().GetSilenceMs() > 0
	}).GetHeartbeat()
	require.EqualValues(t, 42, hb.GetLastSlot(), "the heartbeat must report the last slot actually written")
	require.Greater(t, hb.GetExpectedSlot(), hb.GetLastSlot(), "sampleEvent is a historical slot, so the feed reads as behind")
}

func TestGRPC_HeartbeatDisabledByZero(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{HeartbeatInterval: 0})
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)
	hub.Emit(sampleEvent())

	// Only the block arrives; nothing synthesizes a heartbeat behind our back.
	ev, err := sub.Recv()
	require.NoError(t, err)
	require.NotNil(t, ev.GetBlock())
	require.Nil(t, ev.GetHeartbeat())
}

// TestGRPC_ServerStreamingStubIsStillServed is the wire-compatibility claim:
// CloseSend reproduces an old stub's half-close, which must still be served.
func TestGRPC_ServerStreamingStubIsStillServed(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{})
	sub := subscribeGRPC(authCtx(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{})
	require.NoError(t, sub.CloseSend())

	waitSubscribed(t, hub, 1)
	hub.Emit(sampleEvent())

	ev, err := sub.Recv()
	require.NoError(t, err)
	require.EqualValues(t, 42, ev.GetBlock().GetSlot(), "half-close must not end the response stream")
}

// TestGRPC_HalfCloseWithoutSelectingIsRejected pins the case bidi adds: a
// client that opens the stream and closes it without ever selecting.
func TestGRPC_HalfCloseWithoutSelectingIsRejected(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{})
	sub, err := client.Subscribe(authCtx(t, rig, "sub-1"))
	require.NoError(t, err)
	require.NoError(t, sub.CloseSend())

	_, err = sub.Recv()
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Zero(t, hub.SubscriberCount(), "nothing was selected, so nothing is subscribed")
}

func TestGRPC_AcceptsRefreshedTokenMidStream(t *testing.T) {
	client, _, hub, rig := newGRPCTestServer(t, &Config{HeartbeatInterval: 20 * time.Millisecond})
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: streamToken(t, rig, "sub-1")}))

	// The proof the refresh did not disturb delivery is that frames keep
	// arriving afterwards.
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetHeartbeat() != nil }))
	hub.Emit(sampleEvent())
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }))
	require.Equal(t, 1, hub.SubscriberCount(), "a refresh must not churn the subscription")
}

// recvEnd drains the stream until it fails and returns that error.
func recvEnd(t *testing.T, sub grpc.BidiStreamingClient[streamv1.SubscribeRequest, streamv1.BlockEvent]) error {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		if _, err := sub.Recv(); err != nil {
			return err
		}
	}
	t.Fatal("stream did not end")
	return nil
}

// TestGRPC_FailedRefreshEndsStream: a garbage refresh ends the stream.
func TestGRPC_FailedRefreshEndsStream(t *testing.T) {
	auth := newSubjectAuth(map[string]string{testTok1: testSubject})
	client, _, hub := newGRPCTestServerWithAuth(t, &Config{}, auth)
	sub := subscribeGRPC(bearerCtx(t, testTok1), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: "not-a-jwt"}))

	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
	waitSubscribed(t, hub, 0)
}

// TestGRPC_FailedReauthEndsStream: the token stops verifying, so the stream ends.
func TestGRPC_FailedReauthEndsStream(t *testing.T) {
	auth := &revocableAuth{}
	client, _, hub := newGRPCTestServerWithAuth(t, &Config{ReauthInterval: 20 * time.Millisecond}, auth)
	sub := subscribeGRPC(ctxDeadline(t), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	auth.revoked.Store(true)

	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
	waitSubscribed(t, hub, 0)
}

// TestGRPC_ReauthChecksRefreshedToken: after an accepted refresh the original
// token is no longer consulted, and the refreshed one ends the stream.
func TestGRPC_ReauthChecksRefreshedToken(t *testing.T) {
	auth := newSubjectAuth(map[string]string{testTok1: testSubject, testTok2: testSubject})
	client, _, hub := newGRPCTestServerWithAuth(t, &Config{ReauthInterval: 20 * time.Millisecond}, auth)
	sub := subscribeGRPC(bearerCtx(t, testTok1), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: testTok2}))
	// Refresh once, then at least one re-auth tick on tok-2.
	require.Eventually(t, func() bool { return auth.authenticated(testTok2) >= 2 },
		3*time.Second, 5*time.Millisecond)

	hub.Emit(sampleEvent())
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }))

	auth.revoke(testTok2)
	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
}

// TestGRPC_RefreshRejectsDifferentSubject: the token verifies but belongs to
// someone else, which ends the stream.
func TestGRPC_RefreshRejectsDifferentSubject(t *testing.T) {
	auth := newSubjectAuth(map[string]string{testTok1: testSubject, testTok2: "sub-2"})
	client, _, hub := newGRPCTestServerWithAuth(t, &Config{}, auth)
	sub := subscribeGRPC(bearerCtx(t, testTok1), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: testTok2}))

	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
}

// pushRig starts a publish-enabled server where tok-pub holds the grant and
// tok-ro does not, and opens a stream authenticated with the given token.
func pushRig(t *testing.T, tok string, pub BlockPublisher) (grpc.BidiStreamingClient[streamv1.SubscribeRequest, streamv1.BlockEvent], *subjectAuth, *streamhub.Service) {
	t.Helper()
	auth := newSubjectAuth(map[string]string{"tok-pub": testSubject, "tok-ro": testSubject})
	auth.grant("tok-pub")
	client, _, hub := newGRPCTestServerWithPublisher(t, &Config{HeartbeatInterval: 20 * time.Millisecond}, auth, pub)
	sub := subscribeGRPC(bearerCtx(t, tok), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)
	return sub, auth, hub
}

func TestGRPC_PushWithoutGrantIsDenied(t *testing.T) {
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, _ := pushRig(t, "tok-ro", pub)
	total, denied := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishDenied)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))

	require.Equal(t, codes.PermissionDenied, status.Code(recvEnd(t, sub)))
	require.Zero(t, pub.published())
	require.Equal(t, total+1, streamPublishTotal(t))
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

// TestGRPC_PushWithNilPublisherIsDenied: the public listener has no publisher,
// so a token with the stream:publish grant is still denied there.
func TestGRPC_PushWithNilPublisherIsDenied(t *testing.T) {
	sub, _, _ := pushRig(t, "tok-pub", nil)
	total, denied := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishDenied)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))

	require.Equal(t, codes.PermissionDenied, status.Code(recvEnd(t, sub)))
	require.Equal(t, total+1, streamPublishTotal(t))
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

// TestGRPC_PushWithRevokedTokenIsUnauthenticated: the token verified at connect no longer verifies
// when the push arrives.
func TestGRPC_PushWithRevokedTokenIsUnauthenticated(t *testing.T) {
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, auth, _ := pushRig(t, "tok-pub", pub)
	total, denied := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishDenied)

	auth.revoke("tok-pub")
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))

	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
	require.Zero(t, pub.published())
	require.Equal(t, total+1, streamPublishTotal(t))
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

// TestGRPC_PushOnPublicListenerWithRevokedTokenIsUnauthenticated: on a server
// without a publisher, a block whose token no longer verifies fails the
// re-verification before the missing publisher is considered.
func TestGRPC_PushOnPublicListenerWithRevokedTokenIsUnauthenticated(t *testing.T) {
	sub, auth, _ := pushRig(t, "tok-pub", nil)
	total, denied := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishDenied)

	auth.revoke("tok-pub")
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))

	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
	require.Equal(t, total+1, streamPublishTotal(t))
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

func TestGRPC_RefreshWithGrantAndBlockInOneMessageIsAccepted(t *testing.T) {
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, hub := pushRig(t, "tok-ro", pub)
	total, accepted := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishAccepted)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: "tok-pub", Block: []byte{7}}))

	require.Eventually(t, func() bool { return streamPublishCount(t, telemetry.StreamPublishAccepted) == accepted+1 }, 3*time.Second, 5*time.Millisecond)
	require.Equal(t, total+1, streamPublishTotal(t))
	require.Equal(t, 1, pub.published())
	hub.Emit(sampleEvent())
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }), "stream stays open")
}

func TestGRPC_InvalidTokenWithBlockIsDeniedOnce(t *testing.T) {
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, _ := pushRig(t, "tok-pub", pub)
	total, denied := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishDenied)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: "garbage", Block: []byte{1}}))

	require.Equal(t, codes.Unauthenticated, status.Code(recvEnd(t, sub)))
	require.Zero(t, pub.published())
	require.Equal(t, total+1, streamPublishTotal(t))
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

// TestGRPC_TokenDowngradeDeniesPush: CanPublish is read at push time, not
// cached from the connect-time identity.
func TestGRPC_TokenDowngradeDeniesPush(t *testing.T) {
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, _ := pushRig(t, "tok-pub", pub)
	denied := streamPublishCount(t, telemetry.StreamPublishDenied)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: "tok-ro"}))
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{1}}))

	require.Equal(t, codes.PermissionDenied, status.Code(recvEnd(t, sub)))
	require.Zero(t, pub.published())
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

// TestGRPC_InvalidPushKeepsStreamOpen: an undecodable block is counted by its
// outcome and does not end the stream.
func TestGRPC_InvalidPushKeepsStreamOpen(t *testing.T) {
	pub := &fakePublisher{outcome: telemetry.StreamPublishInvalid}
	sub, _, hub := pushRig(t, "tok-pub", pub)
	total, invalid := streamPublishTotal(t), streamPublishCount(t, telemetry.StreamPublishInvalid)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte("garbage")}))

	require.Eventually(t, func() bool { return streamPublishCount(t, telemetry.StreamPublishInvalid) == invalid+1 }, 3*time.Second, 5*time.Millisecond)
	require.Equal(t, total+1, streamPublishTotal(t))
	hub.Emit(sampleEvent())
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }))
}

// TestGRPC_PublishOnAcceptsLargestBlockWithToken: the limit fits the largest
// compressed block plus a JWT-sized token in the same message (ADR-0011).
func TestGRPC_PublishOnAcceptsLargestBlockWithToken(t *testing.T) {
	long := strings.Repeat("j", 4<<10)
	auth := newSubjectAuth(map[string]string{"tok-pub": testSubject, long: testSubject})
	auth.grant("tok-pub")
	auth.grant(long)
	pub := &fakePublisher{outcome: telemetry.StreamPublishInvalid}
	client, _, hub := newGRPCTestServerWithPublisher(t, &Config{HeartbeatInterval: 20 * time.Millisecond}, auth, pub)
	sub := subscribeGRPC(bearerCtx(t, "tok-pub"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)
	invalid := streamPublishCount(t, telemetry.StreamPublishInvalid)

	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: long, Block: make([]byte, consensus.MaxCompressedGossipSize())}))

	require.Eventually(t, func() bool { return streamPublishCount(t, telemetry.StreamPublishInvalid) == invalid+1 }, 5*time.Second, 5*time.Millisecond)
	require.Equal(t, 1, pub.published())
}

// TestGRPC_ConsumerListenerRejectsMessageOver64KiB: a server without a
// publisher (the public stream_grpc_addr listener) caps receives at 64 KiB and
// ends the stream.
func TestGRPC_ConsumerListenerRejectsMessageOver64KiB(t *testing.T) {
	// given
	sub, _, _ := pushRig(t, "tok-pub", nil)
	total := streamPublishTotal(t)

	// when
	_ = sub.Send(&streamv1.SubscribeRequest{Block: make([]byte, 64<<10+1)})

	// then
	require.Equal(t, codes.ResourceExhausted, status.Code(recvEnd(t, sub)))
	require.Equal(t, total, streamPublishTotal(t), "the oversized message is dropped by gRPC before any publish accounting")
}

// TestGRPC_ConsumerListenerAcceptsLargeTokenRefresh: the 64 KiB cap leaves room
// for a JWT-sized token, and the refresh does not disturb delivery.
func TestGRPC_ConsumerListenerAcceptsLargeTokenRefresh(t *testing.T) {
	// given
	long := strings.Repeat("j", 4<<10)
	auth := newSubjectAuth(map[string]string{"tok": testSubject, long: testSubject})
	client, _, hub := newGRPCTestServerWithPublisher(t, &Config{HeartbeatInterval: 20 * time.Millisecond}, auth, nil)
	sub := subscribeGRPC(bearerCtx(t, "tok"), t, client, &streamv1.SubscribeRequest{})
	waitSubscribed(t, hub, 1)

	// when
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: long}))

	// then
	// Under a limit below 4 KiB the stream would close instead, so this never
	// becomes true.
	require.Eventually(t, func() bool { return auth.authenticated(long) > 0 },
		3*time.Second, 5*time.Millisecond, "the large refresh was never read")
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetHeartbeat() != nil }))
}

// TestGRPC_HalfCloseAfterFirstMessageKeepsStreaming: the receive goroutine
// exits silently on io.EOF while events keep flowing.
func TestGRPC_HalfCloseAfterFirstMessageKeepsStreaming(t *testing.T) {
	sub, _, hub := pushRig(t, "tok-pub", &fakePublisher{outcome: telemetry.StreamPublishAccepted})
	total := streamPublishTotal(t)

	require.NoError(t, sub.CloseSend())

	// A heartbeat after the half-close shows the stream was not canceled.
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetHeartbeat() != nil }))
	hub.Emit(sampleEvent())
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }))
	require.Equal(t, total, streamPublishTotal(t))
}

// TestGRPC_RefreshWithBlockVerifiesTokenOnce: a message carrying both a token
// and a block reuses the refresh result for the publish check instead of
// verifying the token a second time.
func TestGRPC_RefreshWithBlockVerifiesTokenOnce(t *testing.T) {
	// given
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, auth, _ := pushRig(t, "tok-ro", pub)
	require.Zero(t, auth.authenticated("tok-pub"))

	// when
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Token: "tok-pub", Block: []byte{7}}))

	// then
	require.Eventually(t, func() bool { return pub.published() == 1 }, 3*time.Second, 5*time.Millisecond)
	require.Equal(t, 1, auth.authenticated("tok-pub"), "the publish check must reuse the refresh verification")
}

// failingRecvStream is a server stream whose Recv always fails with err.
type failingRecvStream struct {
	grpc.BidiStreamingServer[streamv1.SubscribeRequest, streamv1.BlockEvent]
	err error
}

func (s failingRecvStream) Recv() (*streamv1.SubscribeRequest, error) { return nil, s.err }

// TestRecvLoop_RecvErrorCancelsStreamExceptEOF: a dead stream ends Subscribe
// with the Recv error, while a half-close (io.EOF) leaves the stream running.
func TestRecvLoop_RecvErrorCancelsStreamExceptEOF(t *testing.T) {
	boom := status.Error(codes.Internal, "boom")
	for _, tc := range []struct {
		name      string
		err       error
		wantCause error
	}{
		{"non-EOF cancels with cause", boom, boom},
		{"EOF is silent", io.EOF, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			// when
			recvLoop(failingRecvStream{err: tc.err}, nil, nil, cancel)

			// then
			if tc.wantCause == nil {
				require.NoError(t, ctx.Err(), "half-close must not cancel the stream")
				return
			}
			require.Equal(t, tc.wantCause, context.Cause(ctx))
		})
	}
}
