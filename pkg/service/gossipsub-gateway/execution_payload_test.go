package gossipsub_gateway

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/golang/snappy"
	libp2ppubsub "github.com/libp2p/go-libp2p-pubsub"
	pubsubpb "github.com/libp2p/go-libp2p-pubsub/pb"
	"github.com/libp2p/go-libp2p/core/peer"
	mocknet "github.com/libp2p/go-libp2p/p2p/net/mock"
	"github.com/stretchr/testify/require"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	commonhash "github.com/getoptimum/optimum-common/pkg/hash"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/config"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

const testExecutionPayloadTopic = "/eth2/deadbeef/execution_payload/ssz_snappy"

func TestExecutionPayloadAboveTheOldMeshCapIsPublished(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)

	payload := make([]byte, config.DefaultMaxMessageSize+1)
	beforeRecv := executionPayloadCount(t, "execution_payload_received_total", "cl")
	beforeSkip := executionPayloadCount(t, "execution_payload_skipped_total", "mump2p")

	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{
		Topic: testExecutionPayloadTopic, Message: payload,
	})

	_, seen := svc.messagesMap.Get(commonhash.XXHash(payload))
	require.True(t, seen, "a payload above the old 1 MiB mesh budget still reaches the publish path")
	require.Equal(t, beforeRecv+1, executionPayloadCount(t, "execution_payload_received_total", "cl"))
	require.Equal(t, beforeSkip, executionPayloadCount(t, "execution_payload_skipped_total", "mump2p"))
}

func TestExecutionPayloadBoundary(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)

	exact := make([]byte, consensus.MaxCompressedGossipSize())
	exact[0] = 1
	beforeRecv := executionPayloadCount(t, "execution_payload_received_total", "cl")
	beforeSkip := executionPayloadCount(t, "execution_payload_skipped_total", "mump2p")
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{
		Topic: testExecutionPayloadTopic, Message: exact,
	})
	_, seen := svc.messagesMap.Get(commonhash.XXHash(exact))
	require.True(t, seen, "a payload at the consensus budget must be forwarded")
	require.Equal(t, beforeRecv+1, executionPayloadCount(t, "execution_payload_received_total", "cl"))
	require.Equal(t, beforeSkip, executionPayloadCount(t, "execution_payload_skipped_total", "mump2p"))

	over := make([]byte, consensus.MaxCompressedGossipSize()+1)
	over[0] = 2
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{
		Topic: testExecutionPayloadTopic, Message: over,
	})
	_, seen = svc.messagesMap.Get(commonhash.XXHash(over))
	require.False(t, seen, "one byte over the consensus budget must be skipped before publish")
	require.Equal(t, beforeSkip+1, executionPayloadCount(t, "execution_payload_skipped_total", "mump2p"))
}

func TestExecutionPayloadTracerLogsEveryLibP2PCopy(t *testing.T) {
	logs, buf := arrivalLogger()
	tr := &executionPayloadTracer{log: logs}
	payload := []byte{9, 8, 7}
	from := peer.ID("prysm")

	tr.DeliverMessage(pubsubMessage(testExecutionPayloadTopic, payload, from))
	tr.DuplicateMessage(pubsubMessage(testExecutionPayloadTopic, payload, from))
	tr.DeliverMessage(pubsubMessage("/eth2/deadbeef/beacon_block/ssz_snappy", payload, from))
	tr.DeliverMessage(pubsubMessage("/eth2/deadbeef/execution_payload_bid/ssz_snappy", payload, from))

	lines := arrivals(t, buf)
	require.Len(t, lines, 2, "first and duplicate copies are logged, other topics are not")
	for i, line := range lines {
		require.Equal(t, "cl", line["direction"])
		require.Equal(t, executionPayloadHash(payload), line["payload_hash"])
		require.Equal(t, from.String(), line["peer"])
		require.Equal(t, i == 0, line["first_seen"])
		require.Positive(t, line["received_at_ms"])
	}
}

func TestExecutionPayloadTracerMeasuresRemoteDuplicatesOnly(t *testing.T) {
	logs, _ := arrivalLogger()
	self := peer.ID("self-gw")
	remote := peer.ID("prysm")
	remote2 := peer.ID("lighthouse")
	libp2pWon := []byte{9, 8, 7}
	mump2pWon := []byte{6, 5, 4}

	var calls int
	var gotTopic string
	var gotData []byte
	var gotRecvAt int64
	tr := &executionPayloadTracer{
		log:    logs,
		selfID: self,
		onDuplicate: func(topic string, data []byte, recvAt int64) {
			calls++
			gotTopic, gotData, gotRecvAt = topic, data, recvAt
		},
	}

	// When libp2p wins (remote DeliverMessage), subsequent remote duplicates must not trigger onDuplicate.
	tr.DeliverMessage(pubsubMessage(testExecutionPayloadTopic, libp2pWon, remote))
	tr.DuplicateMessage(pubsubMessage(testExecutionPayloadTopic, libp2pWon, remote2))
	// Self duplicates and oversized duplicates must not trigger onDuplicate.
	tr.DuplicateMessage(pubsubMessage(testExecutionPayloadTopic, mump2pWon, self))
	tr.DuplicateMessage(pubsubMessage(testExecutionPayloadTopic, make([]byte, consensus.MaxCompressedGossipSize()+1), remote))
	require.Zero(t, calls)

	// When mump2p wins (self DeliverMessage), only the first remote duplicate triggers onDuplicate.
	tr.DeliverMessage(pubsubMessage(testExecutionPayloadTopic, mump2pWon, self))
	tr.DuplicateMessage(pubsubMessage(testExecutionPayloadTopic, mump2pWon, remote))
	tr.DuplicateMessage(pubsubMessage(testExecutionPayloadTopic, mump2pWon, remote2))
	require.Equal(t, 1, calls)
	require.Equal(t, testExecutionPayloadTopic, gotTopic)
	require.Equal(t, mump2pWon, gotData)
	require.Positive(t, gotRecvAt)
}

// Runs real GossipSub with the gateway's StrictNoSign policy: pubsub skips
// validation there, so a tracer hooked on ValidateMessage would log nothing.
func TestExecutionPayloadTracerLogsFirstCopyOnRealHost(t *testing.T) {
	ctx := t.Context()
	mn, err := mocknet.FullMeshConnected(2)
	require.NoError(t, err)
	hosts := mn.Hosts()

	logs, buf := arrivalLogger()
	msgID := libp2ppubsub.WithMessageIdFn(func(m *pubsubpb.Message) string { return string(m.Data) })
	opts := []libp2ppubsub.Option{libp2ppubsub.WithMessageSignaturePolicy(libp2ppubsub.StrictNoSign), msgID}

	sender, err := libp2ppubsub.NewGossipSub(ctx, hosts[0], opts...)
	require.NoError(t, err)
	receiver, err := libp2ppubsub.NewGossipSub(ctx, hosts[1],
		append(opts, libp2ppubsub.WithRawTracer(&executionPayloadTracer{log: logs}))...)
	require.NoError(t, err)

	sendTopic, err := sender.Join(testExecutionPayloadTopic)
	require.NoError(t, err)
	recvTopic, err := receiver.Join(testExecutionPayloadTopic)
	require.NoError(t, err)
	sub, err := recvTopic.Subscribe()
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(sendTopic.ListPeers()) == 1 }, 5*time.Second, 10*time.Millisecond)

	payload := []byte{9, 8, 7}
	require.NoError(t, sendTopic.Publish(ctx, payload))
	_, err = sub.Next(ctx)
	require.NoError(t, err)

	lines := arrivals(t, buf)
	require.Len(t, lines, 1)
	require.Equal(t, true, lines[0]["first_seen"])
	require.Equal(t, executionPayloadHash(payload), lines[0]["payload_hash"])
	require.Equal(t, hosts[0].ID().String(), lines[0]["peer"])
}

func TestExecutionPayloadMumP2PArrivalIsStampedAtReceive(t *testing.T) {
	logs, buf := arrivalLogger()
	svc := &Service{log: logs, nodeMumP2PStr: "self-node"}
	payload := []byte{9, 8, 7}

	svc.logMumP2PExecutionPayloadArrival(&commonentities.P2PMessage{
		SourceNodeID: svc.nodeMumP2PStr, Topic: testExecutionPayloadTopic, Message: payload,
	})
	svc.logMumP2PExecutionPayloadArrival(&commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: "/eth2/deadbeef/beacon_block/ssz_snappy", Message: payload,
	})
	svc.logMumP2PExecutionPayloadArrival(&commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: make([]byte, consensus.MaxCompressedGossipSize()+1),
	})
	svc.logMumP2PExecutionPayloadArrival(&commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: payload,
	})

	lines := arrivals(t, buf)
	require.Len(t, lines, 1, "only an in-budget envelope from another node is logged")
	require.Equal(t, "mump2p", lines[0]["direction"])
	require.Equal(t, testPeerID, lines[0]["source_node_id"])
	require.Equal(t, executionPayloadHash(payload), lines[0]["payload_hash"], "joins the libp2p line for the same envelope")
}

func arrivalLogger() (logger.AppLogger, *bytes.Buffer) {
	buf := &bytes.Buffer{}
	return logger.InitLogger([]io.Writer{buf}, logger.Info), buf
}

func arrivals(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for raw := range bytes.SplitSeq(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(raw) == 0 {
			continue
		}
		line := map[string]any{}
		require.NoError(t, json.Unmarshal(raw, &line))
		if line["msg"] == "execution_payload arrived" {
			out = append(out, line)
		}
	}
	return out
}

func pubsubMessage(topic string, data []byte, from peer.ID) *libp2ppubsub.Message {
	return &libp2ppubsub.Message{
		Message:      &pubsubpb.Message{Topic: &topic, Data: data},
		ReceivedFrom: from,
	}
}

func TestExecutionPayloadDuplicateCountsOnce(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)

	payload := []byte{1, 2, 3}
	before := executionPayloadCount(t, "execution_payload_received_total", "cl")
	msg := &entities.CLMessage{Topic: testExecutionPayloadTopic, Message: payload}
	svc.processCLExecutionPayload(svc.log, msg)
	svc.processCLExecutionPayload(svc.log, msg)
	require.Equal(t, before+1, executionPayloadCount(t, "execution_payload_received_total", "cl"))
}

func TestExecutionPayloadReachesTheCL(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)

	payload := []byte{7, 8, 9}
	before := executionPayloadCount(t, "execution_payload_received_total", "mump2p")
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: payload,
	})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := sub.Next(ctx)
	require.NoError(t, err, "an in-budget envelope must reach the CL")
	require.Equal(t, payload, got.Data)
	require.Equal(t, before+1, executionPayloadCount(t, "execution_payload_received_total", "mump2p"))

	beforeSkip := executionPayloadCount(t, "execution_payload_skipped_total", "cl")
	oversized := make([]byte, consensus.MaxCompressedGossipSize()+1)
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID,
		Topic:        testExecutionPayloadTopic,
		Message:      oversized,
	})
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID,
		Topic:        testExecutionPayloadTopic,
		Message:      oversized,
	})
	idle, cancelIdle := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancelIdle()
	_, err = sub.Next(idle)
	require.Error(t, err, "an oversized envelope must not reach the CL")
	require.Equal(t, beforeSkip+1, executionPayloadCount(t, "execution_payload_skipped_total", "cl"))
}

func TestExecutionPayloadRelayDoesNotReachTheCL(t *testing.T) {
	svc, _ := newGatewayOfType(t, commonentities.GatewayTypeRelay)
	t.Cleanup(svc.messagesMap.Close)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)

	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: []byte{4, 5, 6},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	_, err := sub.Next(ctx)
	require.Error(t, err, "a relay must not deliver the envelope to its CL")
}

func TestExecutionPayloadPropagationOffDoesNotCountSkip(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)
	disablePropagation(t, svc)

	before := executionPayloadCount(t, "execution_payload_skipped_total", directionCL)
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID,
		Topic:        testExecutionPayloadTopic,
		Message:      make([]byte, consensus.MaxCompressedGossipSize()+1),
	})
	require.Equal(t, before, executionPayloadCount(t, "execution_payload_skipped_total", directionCL))
}

func TestExecutionPayloadPropagationOffDoesNotDeliverToCL(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)
	disablePropagation(t, svc)

	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: []byte{11, 12, 13},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	_, err := sub.Next(ctx)
	require.Error(t, err, "in-budget envelope must not reach the CL when propagation is disabled")
}

func TestExecutionPayloadHermesReachesTheCL(t *testing.T) {
	svc, _ := newGatewayOfType(t, commonentities.GatewayTypeHermes)
	t.Cleanup(svc.messagesMap.Close)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)

	payload := []byte{21, 22, 23}
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: payload,
	})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := sub.Next(ctx)
	require.NoError(t, err, "Hermes must deliver execution_payload to its CL")
	require.Equal(t, payload, got.Data)
}

func TestExecutionPayloadSelfEchoDoesNotReachTheCL(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)

	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: svc.nodeMumP2PStr, Topic: testExecutionPayloadTopic, Message: []byte{31, 32, 33},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	_, err := sub.Next(ctx)
	require.Error(t, err, "a self-echoed mump2p envelope must not be forwarded to the CL")
}

func TestExecutionPayloadCrossDirectionDedup(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)

	// CL receives first -> mump2p copy of the same bytes must not loop back to CL.
	fromCL := []byte{41, 42, 43}
	beforeMum := executionPayloadCount(t, "execution_payload_received_total", directionMumP2P)
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{
		Topic: testExecutionPayloadTopic, Message: fromCL,
	})
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: fromCL,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	_, err := sub.Next(ctx)
	require.Error(t, err, "envelope already seen from CL must not be echoed back to CL")
	require.Equal(t, beforeMum, executionPayloadCount(t, "execution_payload_received_total", directionMumP2P))

	// mump2p receives first -> CL copy of the same bytes must not be counted/re-published.
	fromMum := []byte{51, 52, 53}
	beforeCL := executionPayloadCount(t, "execution_payload_received_total", directionCL)
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: fromMum,
	})
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{
		Topic: testExecutionPayloadTopic, Message: fromMum,
	})
	require.Equal(t, beforeCL, executionPayloadCount(t, "execution_payload_received_total", directionCL))
}

func makeEnvelopeForSlot(slot uint64) []byte {
	ssz := make([]byte, 720)
	binary.LittleEndian.PutUint32(ssz[0:4], 100)      // envMessageOffset
	binary.LittleEndian.PutUint32(ssz[100:104], 80)   // envPayloadInnerOff
	binary.LittleEndian.PutUint64(ssz[712:720], slot) // slot_number
	return snappy.Encode(nil, ssz)
}

func TestExecutionPayloadStaleSlotIsNotForwarded(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)
	sub := joinCLTopic(t, svc, testExecutionPayloadTopic)

	current := chainstate.CurrentSlot(time.Now())
	stale := makeEnvelopeForSlot(current - staleSlotThreshold - 1)
	fresh := makeEnvelopeForSlot(current)

	// mump2p -> CL: stale envelope must not reach the CL, fresh must.
	beforeMum := executionPayloadCount(t, "execution_payload_received_total", directionMumP2P)
	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: stale,
	})
	idle, cancelIdle := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancelIdle()
	_, err := sub.Next(idle)
	require.Error(t, err, "stale mump2p envelope must not be forwarded to CL")
	require.Equal(t, beforeMum, executionPayloadCount(t, "execution_payload_received_total", directionMumP2P))

	svc.processMumP2PMessage(svc.log, &commonentities.P2PMessage{
		SourceNodeID: testPeerID, Topic: testExecutionPayloadTopic, Message: fresh,
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := sub.Next(ctx)
	require.NoError(t, err, "fresh mump2p envelope must reach CL")
	require.Equal(t, fresh, got.Data)

	// CL -> mump2p: stale envelope must not be published or cached in messagesMap.
	beforeCL := executionPayloadCount(t, "execution_payload_received_total", directionCL)
	svc.processCLExecutionPayload(svc.log, &entities.CLMessage{
		Topic: testExecutionPayloadTopic, Message: stale,
	})
	_, seen := svc.messagesMap.Get(commonhash.XXHash(stale))
	require.False(t, seen, "stale CL envelope must be dropped before dedup/publish")
	require.Equal(t, beforeCL, executionPayloadCount(t, "execution_payload_received_total", directionCL))
}

func TestExecutionPayloadArrivalBucketsResolveAbove5s(t *testing.T) {
	svc, _ := newGateway(t)
	t.Cleanup(svc.messagesMap.Close)
	telemetry.InitMetrics(t.Context(), svc.log, svc.cfg)

	const slotStart int64 = 1_000_000
	telemetry.RecordExecutionPayloadArrival(entities.SourceMumP2P, slotStart+7500, slotStart)

	families, err := telemetry.CustomRegistry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if !strings.HasSuffix(family.GetName(), "execution_payload_arrival_mump2p_ms") {
			continue
		}
		h := family.Metric[0].GetHistogram()
		var le5000, le9000 uint64
		for _, b := range h.GetBucket() {
			if b.GetUpperBound() == 5000 {
				le5000 = b.GetCumulativeCount()
			}
			if b.GetUpperBound() == 9000 {
				le9000 = b.GetCumulativeCount()
			}
		}
		require.Greater(t, le9000, le5000, "7500ms arrival must land in a finite bucket above 5000ms")
		return
	}
	t.Fatal("execution_payload_arrival_mump2p_ms metric not registered")
}

func executionPayloadCount(t *testing.T, name, direction string) float64 {
	t.Helper()
	families, err := telemetry.CustomRegistry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if !strings.HasSuffix(family.GetName(), name) {
			continue
		}
		for _, metric := range family.Metric {
			for _, label := range metric.Label {
				if label.GetName() == "direction" && label.GetValue() == direction {
					return metric.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}
