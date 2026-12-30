package gossipsub_gateway

import (
	"context"
	"testing"
	"time"

	libp2ppubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/stretchr/testify/require"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

// newStreamEnvelopeHarness is newStreamPublishHarness on the execution_payload topic.
func newStreamEnvelopeHarness(t *testing.T) (svc *Service, clSub *libp2ppubsub.Subscription, events *streamhub.Subscription) {
	t.Helper()
	telemetry.ResetHealth()
	t.Cleanup(telemetry.ResetHealth)
	svc, _ = newGatewayOfType(t, commonentities.GatewayTypePartner)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)
	svc.nodeMumP2P = test_utils.NewTestNode(t.Context(), t, svc.log, "stream-envelope", t.TempDir())
	require.NoError(t, svc.nodeMumP2P.SubscribeTopic(testExecutionPayloadTopic))
	clSub = joinCLTopic(t, svc, testExecutionPayloadTopic)
	svc.streamHub = streamhub.New()
	events = svc.streamHub.SubscribeWithEnvelopes(8)
	t.Cleanup(events.Close)
	return svc, clSub, events
}

func TestPublishStreamEnvelope(t *testing.T) {
	current := func() uint64 { return chainstate.CurrentSlot(time.Now()) }
	for _, tc := range []struct {
		name     string
		envelope func() []byte
		want     telemetry.StreamPublishOutcome
		wantSent bool
	}{
		{name: "accepted", envelope: func() []byte { return makeEnvelopeForSlot(current()) }, want: telemetry.StreamPublishAccepted, wantSent: true},
		{name: "stale", envelope: func() []byte { return makeEnvelopeForSlot(current() - staleSlotThreshold - 1) }, want: telemetry.StreamPublishStale},
		{name: "does not decode", envelope: func() []byte { return []byte("not an envelope") }, want: telemetry.StreamPublishInvalid},
		{name: "over the publish budget", envelope: func() []byte { return make([]byte, consensus.MaxCompressedGossipSize()+1) }, want: telemetry.StreamPublishInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given
			svc, clSub, _ := newStreamEnvelopeHarness(t)
			env := tc.envelope()

			// when
			got := svc.PublishStreamEnvelope(env)

			// then
			require.Equal(t, tc.want, got)
			_, mumSent := svc.statSendMum.Load(testExecutionPayloadTopic)
			require.Equal(t, tc.wantSent, mumSent, "mump2p publish")
			ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
			if tc.wantSent {
				cancel()
				ctx, cancel = context.WithTimeout(t.Context(), 5*time.Second)
			}
			defer cancel()
			msg, err := clSub.Next(ctx)
			if tc.wantSent {
				require.NoError(t, err, "an accepted envelope reaches the CL")
				require.Equal(t, env, msg.Data)
			} else {
				require.Error(t, err, "a refused envelope never reaches the CL")
			}
		})
	}
}

func TestPublishStreamEnvelopeTwiceIsDuplicate(t *testing.T) {
	// given
	svc, _, _ := newStreamEnvelopeHarness(t)
	env := makeEnvelopeForSlot(chainstate.CurrentSlot(time.Now()))
	require.Equal(t, telemetry.StreamPublishAccepted, svc.PublishStreamEnvelope(env))

	// when
	got := svc.PublishStreamEnvelope(env)

	// then
	require.Equal(t, telemetry.StreamPublishDuplicate, got)
}

func TestEnvelopesAreStreamedOncePerSourceAndPayload(t *testing.T) {
	// given
	svc, _, events := newStreamEnvelopeHarness(t)
	current := chainstate.CurrentSlot(time.Now())
	env := makeEnvelopeForSlot(current)
	stale := makeEnvelopeForSlot(current - staleSlotThreshold - 1)

	// when
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{Topic: testExecutionPayloadTopic, Message: env})
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{Topic: testExecutionPayloadTopic, Message: env})
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: env})
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{Topic: testExecutionPayloadTopic, Message: stale})

	// then
	want := []struct {
		source entities.Source
		slot   uint64
		stale  bool
	}{
		{entities.SourceLibP2P, current, false},
		{entities.SourceMumP2P, current, false},
		{entities.SourceLibP2P, current - staleSlotThreshold - 1, true},
	}
	for i, w := range want {
		select {
		case ev := <-events.Events():
			require.Equal(t, streamhub.KindEnvelope, ev.Kind, "event %d", i)
			require.Equal(t, w.source, ev.Source, "event %d", i)
			require.Equal(t, w.slot, ev.Slot, "event %d", i)
			require.Equal(t, w.stale, ev.Stale, "event %d", i)
			require.Equal(t, testExecutionPayloadTopic, ev.Topic, "event %d", i)
			require.EqualValues(t, len(ev.Raw), ev.BlockSizeBytes, "event %d", i)
		case <-time.After(5 * time.Second):
			t.Fatalf("event %d was not streamed", i)
		}
	}
	select {
	case ev := <-events.Events():
		t.Fatalf("the repeated CL copy was streamed again: %+v", ev)
	case <-time.After(250 * time.Millisecond):
	}
}

func TestPushedEnvelopeIsStreamedAsStream(t *testing.T) {
	// given
	svc, _, events := newStreamEnvelopeHarness(t)
	env := makeEnvelopeForSlot(chainstate.CurrentSlot(time.Now()))

	// when
	require.Equal(t, telemetry.StreamPublishAccepted, svc.PublishStreamEnvelope(env))

	// then
	select {
	case ev := <-events.Events():
		require.Equal(t, streamhub.KindEnvelope, ev.Kind)
		require.Equal(t, entities.SourceStream, ev.Source)
		require.Equal(t, env, ev.Raw)
	case <-time.After(5 * time.Second):
		t.Fatal("the pushed envelope was not streamed")
	}
}
