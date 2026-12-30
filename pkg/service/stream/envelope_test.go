package stream

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/getoptimum/optimum-gateway/pkg/entities"
	streamv1 "github.com/getoptimum/optimum-gateway/pkg/service/stream/v1"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

// envelopeRig subscribes on a push listener, the only one that serves execution_payload.
func envelopeRig(t *testing.T, req *streamv1.SubscribeRequest) (grpc.BidiStreamingClient[streamv1.SubscribeRequest, streamv1.BlockEvent], *streamhub.Service) {
	t.Helper()
	auth := newSubjectAuth(map[string]string{"tok-ro": testSubject})
	client, _, hub := newGRPCTestServerWithPublisher(t, &Config{}, auth, &fakePublisher{outcome: telemetry.StreamPublishAccepted})
	sub := subscribeGRPC(bearerCtx(t, "tok-ro"), t, client, req)
	waitSubscribed(t, hub, 1)
	return sub, hub
}

func sampleEnvelope() *streamhub.BlockEvent {
	return &streamhub.BlockEvent{
		Kind:           streamhub.KindEnvelope,
		Slot:           43,
		BlockSizeBytes: 9,
		Topic:          "execution_payload",
		Source:         entities.SourceMumP2P,
		Raw:            []byte("envelope!"),
	}
}

func TestGRPC_EnvelopesOnlyForSubscribersThatAskForThem(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   string
		topics []string
		want   bool
	}{
		{"default topics get blocks only", modeRaw, nil, false},
		{"beacon_block alone gets blocks only", modeRaw, []string{"beacon_block"}, false},
		{"execution_payload adds envelopes", modeRaw, []string{"beacon_block", "execution_payload"}, true},
		{"metadata mode omits envelope bytes", modeMetadata, []string{"execution_payload"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given
			sub, hub := envelopeRig(t, &streamv1.SubscribeRequest{Mode: tc.mode, Topics: tc.topics})

			// when
			hub.Emit(sampleEnvelope())
			hub.Emit(sampleEvent())

			// then
			ev, err := sub.Recv()
			require.NoError(t, err)
			if tc.want {
				env := ev.GetEnvelope()
				require.NotNil(t, env)
				require.EqualValues(t, 43, env.GetSlot())
				require.EqualValues(t, 9, env.GetSizeBytes())
				require.Equal(t, "execution_payload", env.GetTopic())
				require.Equal(t, "mump2p", env.GetSource())
				if tc.mode == modeRaw {
					require.Equal(t, []byte("envelope!"), env.GetRaw())
				} else {
					require.Empty(t, env.GetRaw())
				}
				ev, err = sub.Recv()
				require.NoError(t, err)
			}
			require.EqualValues(t, 42, ev.GetBlock().GetSlot(), "the block follows the envelope, or is the first frame when envelopes were not asked for")
		})
	}
}

func TestGRPC_PublicListenerRefusesExecutionPayload(t *testing.T) {
	// given: the consumer listener, which has no publisher
	client, _, hub, rig := newGRPCTestServer(t, &Config{})

	// when
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Mode: modeRaw, Topics: []string{"execution_payload"}})
	_, err := sub.Recv()

	// then
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Zero(t, hub.SubscriberCount())
}

func TestGRPC_UnknownTopicIsRejected(t *testing.T) {
	// given
	client, _, hub, rig := newGRPCTestServer(t, &Config{})

	// when
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Topics: []string{"execution_payloads"}})
	_, err := sub.Recv()

	// then
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Zero(t, hub.SubscriberCount())
}

func TestGRPC_EnvelopeOnFirstMessageIsRejectedUncounted(t *testing.T) {
	// given
	client, _, hub, rig := newGRPCTestServer(t, &Config{})
	before := streamPublishTotal(t)

	// when
	sub := subscribeGRPC(authCtxDeadline(t, rig, "sub-1"), t, client, &streamv1.SubscribeRequest{Envelope: []byte{1}})
	_, err := sub.Recv()

	// then
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Zero(t, hub.SubscriberCount())
	require.Equal(t, before, streamPublishTotal(t))
}

func TestGRPC_PushedEnvelopeGoesToTheEnvelopePublisher(t *testing.T) {
	// given
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, hub := pushRig(t, "tok-pub", pub)
	accepted := streamPublishCount(t, telemetry.StreamPublishAccepted)

	// when
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Envelope: []byte("env-bytes")}))

	// then
	require.Eventually(t, func() bool { return streamPublishCount(t, telemetry.StreamPublishAccepted) == accepted+1 }, 3*time.Second, 5*time.Millisecond)
	require.Equal(t, 1, pub.publishedEnvelopes())
	require.Zero(t, pub.published(), "an envelope never reaches the block publisher")
	require.Equal(t, []byte("env-bytes"), *pub.lastEnvelope.Load())
	hub.Emit(sampleEvent())
	require.NotNil(t, recvUntil(t, sub, func(ev *streamv1.BlockEvent) bool { return ev.GetBlock() != nil }), "stream stays open")
}

func TestGRPC_BlockAndEnvelopeInOneMessageAreBothPublished(t *testing.T) {
	// given
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, _ := pushRig(t, "tok-pub", pub)
	accepted := streamPublishCount(t, telemetry.StreamPublishAccepted)

	// when
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Block: []byte{7}, Envelope: []byte{8}}))

	// then
	require.Eventually(t, func() bool { return streamPublishCount(t, telemetry.StreamPublishAccepted) == accepted+2 }, 3*time.Second, 5*time.Millisecond)
	require.Equal(t, 1, pub.published())
	require.Equal(t, 1, pub.publishedEnvelopes())
}

func TestGRPC_PushedEnvelopeWithoutGrantIsDenied(t *testing.T) {
	// given
	pub := &fakePublisher{outcome: telemetry.StreamPublishAccepted}
	sub, _, _ := pushRig(t, "tok-ro", pub)
	denied := streamPublishCount(t, telemetry.StreamPublishDenied)

	// when
	require.NoError(t, sub.Send(&streamv1.SubscribeRequest{Envelope: []byte{1}}))

	// then
	require.Equal(t, codes.PermissionDenied, status.Code(recvEnd(t, sub)))
	require.Zero(t, pub.publishedEnvelopes())
	require.Equal(t, denied+1, streamPublishCount(t, telemetry.StreamPublishDenied))
}

func TestWS_NeverSendsEnvelopes(t *testing.T) {
	// given
	ts, _, hub, rig := newWSTestServer(t, &Config{}, true)
	conn, _, err := dial(ts, "?mode="+modeRaw, streamToken(t, rig, "sub-1"))
	require.NoError(t, err)
	defer conn.Close()
	waitSubscribed(t, hub, 1)

	// when
	hub.Emit(sampleEnvelope())
	hub.Emit(sampleEvent())

	// then
	f := readFrame(t, conn)
	require.Equal(t, frameTypeBlock, f["type"])
	require.EqualValues(t, 42, f["slot"], "the envelope emitted first was skipped")
}
