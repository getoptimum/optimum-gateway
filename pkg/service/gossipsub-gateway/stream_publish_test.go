package gossipsub_gateway

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/service/stream"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

func TestPublishStreamBlock(t *testing.T) {
	const topic = testBlockTopic
	fixture := test_utils.HoodiBeaconBlockMessage1

	for _, tc := range []struct {
		name    string
		setup   func(t *testing.T, svc *Service)
		block   func(t *testing.T) []byte
		want    stream.Outcome
		wantMum bool
		wantCL  bool
	}{
		{
			name: "accepted", want: stream.OutcomeAccepted, wantMum: true, wantCL: true,
		},
		{
			name: "stale behind", want: stream.OutcomeStale,
			block: func(t *testing.T) []byte {
				t.Helper()
				return blockAtSlot(t, fixture, chainstate.CurrentSlot(time.Now())-4)
			},
		},
		{
			name: "stale ahead", want: stream.OutcomeStale,
			block: func(t *testing.T) []byte {
				t.Helper()
				return blockAtSlot(t, fixture, chainstate.CurrentSlot(time.Now())+5) // +5: still stale if a slot boundary passes
			},
		},
		{
			name: "invalid", want: stream.OutcomeInvalid,
			block: func(*testing.T) []byte { return []byte("not a block") },
		},
		{
			name: "propagation disabled", want: stream.OutcomeAccepted, wantMum: true,
			setup: func(t *testing.T, svc *Service) { t.Helper(); disablePropagation(t, svc) },
		},
		{
			name: "no mump2p node", want: stream.OutcomeAccepted, wantCL: true,
			setup: func(_ *testing.T, svc *Service) { svc.nodeMumP2P = nil },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telemetry.ResetHealth()
			t.Cleanup(telemetry.ResetHealth)
			svc, _ := newGatewayOfType(t, commonentities.GatewayTypePartner)
			t.Cleanup(svc.messagesMap.Close)
			svc.nodeMumP2P = test_utils.NewTestNode(t.Context(), t, svc.log, "stream-publish", t.TempDir())
			require.NoError(t, svc.nodeMumP2P.SubscribeTopic(topic))
			clSub := joinCLTopic(t, svc, topic)
			svc.streamHub = streamhub.New()
			events := svc.streamHub.Subscribe(4)
			t.Cleanup(events.Close)
			if tc.block == nil {
				tc.block = func(t *testing.T) []byte {
					t.Helper()
					return blockAtSlot(t, fixture, chainstate.CurrentSlot(time.Now()))
				}
			}
			if tc.setup != nil {
				tc.setup(t, svc)
			}

			require.Equal(t, tc.want, svc.PublishStreamBlock(tc.block(t)))

			_, mumSent := svc.statSendMum.Load(topic)
			require.Equal(t, tc.wantMum, mumSent, "mump2p publish")
			_, clSent := svc.statSendLib.Load(topic)
			require.Equal(t, tc.wantCL, clSent, "CL publish")
			if tc.wantCL {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				_, err := clSub.Next(ctx)
				require.NoError(t, err)
			}

			if tc.want != stream.OutcomeInvalid {
				select {
				case ev := <-events.Events():
					require.Equal(t, entities.SourceStream, ev.Source)
					require.Equal(t, topic, ev.Topic)
					require.Equal(t, tc.want == stream.OutcomeStale, ev.Stale)
				default:
					t.Fatal("expected one block event")
				}
				require.Empty(t, events.Events(), "emitted once")
			} else {
				require.Empty(t, events.Events())
			}

			require.Zero(t, svc.lastBlockReceivedAt.Load())
			require.Zero(t, telemetry.HealthCL())
			require.Zero(t, telemetry.HealthMUM())
		})
	}
}

// A Hermes gateway never forwards a pushed block to the CL, even outside accelerate slots.
func TestPublishStreamBlockHermesTypeGate(t *testing.T) {
	const topic = testBlockTopic
	cur := chainstate.CurrentSlot(time.Now())
	telemetry.ResetHealth()
	t.Cleanup(telemetry.ResetHealth)
	svc, _ := newGatewayOfType(t, commonentities.GatewayTypeHermes, func(b *test_utils.LocalBootstrapServer) {
		b.SetAccelerateResponse(map[string]any{
			"to_slot": cur + 10, "slots": []int64{int64(cur + 1)}, "generated_at_ms": 1,
		})
	})
	t.Cleanup(svc.messagesMap.Close)
	svc.nodeMumP2P = test_utils.NewTestNode(t.Context(), t, svc.log, "stream-publish", t.TempDir())
	require.NoError(t, svc.nodeMumP2P.SubscribeTopic(topic))
	joinCLTopic(t, svc, topic)
	svc.streamHub = streamhub.New()
	events := svc.streamHub.Subscribe(4)
	t.Cleanup(events.Close)
	svc.srvMsgRouter.RefreshAccelerateSlots(context.Background())

	// stays fresh and outside accelerate slots across one slot boundary
	require.Equal(t, stream.OutcomeAccepted, svc.PublishStreamBlock(blockAtSlot(t, test_utils.HoodiBeaconBlockMessage1, cur)))

	_, mumSent := svc.statSendMum.Load(topic)
	require.True(t, mumSent, "mump2p publish")
	_, clSent := svc.statSendLib.Load(topic)
	require.False(t, clSent, "CL publish")
	select {
	case ev := <-events.Events():
		require.Equal(t, entities.SourceStream, ev.Source)
		require.Equal(t, topic, ev.Topic)
		require.False(t, ev.Stale)
	default:
		t.Fatal("expected one block event")
	}
	require.Empty(t, events.Events(), "emitted once")
	require.Zero(t, svc.lastBlockReceivedAt.Load())
	require.Zero(t, telemetry.HealthCL())
	require.Zero(t, telemetry.HealthMUM())
}

// A block already seen from the CL is a duplicate, yet still emitted once for source "stream".
func TestPublishStreamBlockDuplicateOfCLBlock(t *testing.T) {
	const topic = testBlockTopic
	telemetry.ResetHealth()
	t.Cleanup(telemetry.ResetHealth)
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	svc.nodeMumP2P = test_utils.NewTestNode(t.Context(), t, svc.log, "stream-dup", t.TempDir())
	require.NoError(t, svc.nodeMumP2P.SubscribeTopic(topic))
	joinCLTopic(t, svc, topic)
	svc.streamHub = streamhub.New()
	events := svc.streamHub.Subscribe(4)
	t.Cleanup(events.Close)
	block := blockAtSlot(t, test_utils.HoodiBeaconBlockMessage1, chainstate.CurrentSlot(time.Now()))

	svc.processCLBeaconBlock(svc.log, &entities.CLMessage{Topic: topic, Message: block})
	require.Len(t, events.Events(), 1)
	require.Equal(t, entities.SourceLibP2P, (<-events.Events()).Source)
	mumSent, _ := svc.statSendMum.Load(topic)
	clSent, clSentOK := svc.statSendLib.Load(topic)
	lastBlock := svc.lastBlockReceivedAt.Load()
	require.NotZero(t, lastBlock)

	require.Equal(t, stream.OutcomeDuplicate, svc.PublishStreamBlock(block))

	require.Len(t, events.Events(), 1, "emitted once")
	ev := <-events.Events()
	require.Equal(t, entities.SourceStream, ev.Source)
	require.False(t, ev.Stale)
	mumAfter, _ := svc.statSendMum.Load(topic)
	clAfter, clAfterOK := svc.statSendLib.Load(topic)
	require.Equal(t, mumSent, mumAfter)
	require.Equal(t, clSent, clAfter)
	require.Equal(t, clSentOK, clAfterOK)
	require.Equal(t, lastBlock, svc.lastBlockReceivedAt.Load())
}
