package gossipsub_gateway

import (
	"encoding/hex"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	"github.com/getoptimum/optimum-common/pkg/syncx"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

func TestIsDuplicateMessage(t *testing.T) {
	svc := &Service{
		messagesMap: syncx.NewTTLMap[uint64, struct{}](1*time.Minute, 1*time.Minute),
	}

	msg1 := []byte("test message 1")
	msg2 := []byte("test message 2")

	// Tests are sequential - each builds on previous state
	tests := []struct {
		name string
		msg  []byte
		want bool
	}{
		{"first message is not duplicate", msg1, false},
		{"same message is duplicate", msg1, true},
		{"different message is not duplicate", msg2, false},
		{"same different message is now duplicate", msg2, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := svc.isDuplicateMessage(tc.msg)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestHandleMessagesFromCLCachesHash(t *testing.T) {
	svc, _ := newGateway(t)
	topic := "/eth2/deadbeef/beacon_attestation_0/ssz_snappy" // non-beacon block topic avoids publish path

	var wg sync.WaitGroup
	wg.Go(func() {
		svc.handleMessagesFromCL()
	})

	svc.clMessages <- &entities.CLMessage{Topic: topic, Message: []byte("payload")}
	close(svc.clMessages)

	wg.Wait()

	require.True(t, svc.isDuplicateMessage([]byte("payload")), "handler should record message hash")
	svc.messagesMap.Close()
}

func TestHandleMessagesFromMumP2PNodeCachesHash(t *testing.T) {
	svc, _ := newGateway(t)

	var wg sync.WaitGroup
	wg.Go(func() {
		svc.handleMessagesFromMumP2PNode()
	})

	svc.mumP2PMessages <- &commonentities.P2PMessage{
		SourceNodeID: testPeerID,
		Topic:        mumP2PAggregatedMessagesTopic,
		Message:      []byte("payload"),
	}
	close(svc.mumP2PMessages)

	wg.Wait()

	require.True(t, svc.isDuplicateMessage([]byte("payload")), "handler should record message hash")
	svc.messagesMap.Close()
}

func TestHandleMessagesFromMumP2PNode_NotSubscribedTopicSkipsWithoutBadMessage(t *testing.T) {
	startBad := telemetry.GetBadMessagesToCL()

	// Beacon block uses a dedicated topic on mump2p; if the handler proceeds past the
	// subscription check it would publish without SSZ decode, so bad-to-CL must stay flat.
	svc, _ := newGateway(t)
	topic := testBlockTopic
	var wg sync.WaitGroup
	wg.Go(func() {
		svc.handleMessagesFromMumP2PNode()
	})

	svc.mumP2PMessages <- &commonentities.P2PMessage{
		SourceNodeID: testPeerID,
		Topic:        topic,
		Message:      []byte("definitely-not-ssz"),
		MessageID:    "msg-1",
	}
	close(svc.mumP2PMessages)
	wg.Wait()

	require.Equal(t, startBad, telemetry.GetBadMessagesToCL(), "not subscribed topic should skip before mapping/decode")
	_, ok := svc.statSendLib.Load(topic)
	require.False(t, ok, "should not publish/record stats when not subscribed")
	svc.messagesMap.Close()
}

func TestMumP2PSelfMessageLeavesHealthUnchanged(t *testing.T) {
	telemetry.ResetHealth()
	t.Cleanup(telemetry.ResetHealth)
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	svc.nodeMumP2PStr = "self-node"
	topic := testBlockTopic
	raw, err := hex.DecodeString(test_utils.HoodiBeaconBlockMessage1)
	require.NoError(t, err)
	now := func() int64 { return time.Now().UnixMilli() }

	svc.processBeaconBlockArrival(svc.log, topic, raw, now(), entities.SourceMumP2P, "self-node", "")
	svc.processBeaconBlockArrival(svc.log, topic, raw, now(), entities.SourceStream, "", "")
	svc.mumP2PMessages = make(chan *commonentities.P2PMessage, 2)
	svc.mumP2PMessages <- &commonentities.P2PMessage{SourceNodeID: "self-node", Topic: topic, Message: raw}
	close(svc.mumP2PMessages)
	svc.handleMessagesFromMumP2PNode()
	require.Zero(t, svc.lastBlockReceivedAt.Load(), "self echo and stream push must not stamp block health")
	require.Zero(t, telemetry.HealthMUM(), "self echo must not record mump2p health")

	recvAt := now()
	svc.processBeaconBlockArrival(svc.log, topic, raw, recvAt, entities.SourceMumP2P, "other-node", "")
	require.Equal(t, recvAt, svc.lastBlockReceivedAt.Load())

	svc.mumP2PMessages = make(chan *commonentities.P2PMessage, 1)
	svc.mumP2PMessages <- &commonentities.P2PMessage{SourceNodeID: "other-node", Topic: topic, Message: raw}
	close(svc.mumP2PMessages)
	svc.handleMessagesFromMumP2PNode()
	require.Equal(t, int64(1), telemetry.HealthMUM())
}

// Self-echo of a push: the stream push and the mump2p echo of the same block
// are distinct sources, so the hub gets one event for each.
func TestMumP2PSelfEchoOfStreamPushEmitsBothSources(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	svc.nodeMumP2PStr = "self-node"
	hub := streamhub.New()
	svc.streamHub = hub
	sub := hub.Subscribe(4)
	raw, err := hex.DecodeString(test_utils.HoodiBeaconBlockMessage1)
	require.NoError(t, err)

	svc.processBeaconBlockArrival(svc.log, testBlockTopic, raw, time.Now().UnixMilli(), entities.SourceStream, "", "")
	svc.processBeaconBlockArrival(svc.log, testBlockTopic, raw, time.Now().UnixMilli(), entities.SourceMumP2P, "self-node", "")

	var got []entities.Source
	for len(got) < 2 {
		select {
		case ev := <-sub.Events():
			got = append(got, ev.Source)
		default:
			t.Fatalf("expected 2 events, got %v", got)
		}
	}
	require.Equal(t, []entities.Source{entities.SourceStream, entities.SourceMumP2P}, got)
	select {
	case ev := <-sub.Events():
		t.Fatalf("unexpected third event from %s", ev.Source)
	default:
	}
}

func TestPublishToCLTopicRecordHealth(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	topic := testBlockTopic
	joinCLTopic(t, svc, topic)

	for _, tc := range []struct {
		name         string
		topic        string
		recordHealth bool
		wantHealthy  int64
	}{
		{"published and recorded", topic, true, 1},
		{"published without record", topic, false, 0},
		{"unsubscribed topic", "/eth2/deadbeef/other/ssz_snappy", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telemetry.ResetHealth()
			t.Cleanup(telemetry.ResetHealth)
			require.NoError(t, svc.publishToCLTopic([]byte("payload"), tc.topic, tc.recordHealth))
			require.Equal(t, tc.wantHealthy, telemetry.HealthCL())
		})
	}
}

func TestMumP2PBeaconBlockToCLRecordsHealth(t *testing.T) {
	telemetry.ResetHealth()
	t.Cleanup(telemetry.ResetHealth)
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	topic := testBlockTopic
	joinCLTopic(t, svc, topic)
	raw := blockAtSlot(t, test_utils.HoodiBeaconBlockMessage1, chainstate.CurrentSlot(time.Now())) // fresh, else stale gate drops it

	svc.mumP2PMessages = make(chan *commonentities.P2PMessage, 1)
	svc.mumP2PMessages <- &commonentities.P2PMessage{SourceNodeID: "other-node", Topic: topic, Message: raw}
	close(svc.mumP2PMessages)
	svc.handleMessagesFromMumP2PNode()
	require.Equal(t, int64(1), telemetry.HealthCL())
}
