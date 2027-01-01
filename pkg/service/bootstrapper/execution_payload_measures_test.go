package bootstrapper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

// A non-publisher sees the envelope on both transports; both arrival times are kept, so the
// measurements side can compute the mump2p-vs-libp2p win for the slot.
func TestEnvelopeArrivalRecordsBothTransports(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)
	const slot = uint64(42)

	srv.HandleExecutionPayload(entities.SourceLibP2P, slot, 1000)
	srv.HandleExecutionPayload(entities.SourceMumP2P, slot, 1100)

	var got entities.LatencyComparator
	seen := 0
	for {
		req, ok := bootstrap.TryBlockLatencyRequest(500 * time.Millisecond)
		if !ok {
			break
		}
		require.Equal(t, slot, req.Payload.BlockSlot)
		got = req.Payload
		seen++
	}
	require.GreaterOrEqual(t, seen, 1)
	require.Equal(t, int64(1000), got.EnvelopeEthSeenAtMs)
	require.Equal(t, int64(1100), got.EnvelopeMumSeenAtMs)
	require.Zero(t, got.EnvelopeMumPublishedAtMs, "a non-publisher must not set the envelope publish marker")
}

// The libp2p->mump2p forwarder's envelope mump2p-seen is its own publish time, and a later
// mump2p echo must not overwrite it — the publisher-exclusion the win/advantage calc needs.
func TestEnvelopePublisherExclusion(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)
	const slot = uint64(50)

	srv.HandleExecutionPayload(entities.SourceLibP2P, slot, 2000) // received on libp2p
	srv.RecordEnvelopeMumPublishedAt(slot, 2050)                  // forwarded to mump2p
	srv.HandleExecutionPayload(entities.SourceMumP2P, slot, 2080) // own echo arrives later

	var got entities.LatencyComparator
	seen := 0
	for {
		req, ok := bootstrap.TryBlockLatencyRequest(500 * time.Millisecond)
		if !ok {
			break
		}
		require.Equal(t, slot, req.Payload.BlockSlot)
		got = req.Payload
		seen++
	}
	require.GreaterOrEqual(t, seen, 1)
	require.Equal(t, int64(2000), got.EnvelopeEthSeenAtMs)
	require.Equal(t, int64(2050), got.EnvelopeMumPublishedAtMs)
	require.Equal(t, int64(2050), got.EnvelopeMumSeenAtMs, "publisher's envelope mum-seen must be its publish time, not the echo")
}

func TestEnvelopeFirstSeenAndArrivalMetrics(t *testing.T) {
	srv, bootstrap, cfg := getTestSrv(t)
	telemetry.InitMetrics(t.Context(), test_utils.GetClean(t).Log, cfg)

	libBefore := firstSeen(t, "execution_payload_first_seen_libp2p_total")
	mumBefore := firstSeen(t, "execution_payload_first_seen_mump2p_total")
	libArrivalBefore := histogramCount(t, "execution_payload_arrival_libp2p_ms")
	mumArrivalBefore := histogramCount(t, "execution_payload_arrival_mump2p_ms")

	const libFirst = uint64(42)
	slotTime := chainstate.SlotStartTime(libFirst).UnixMilli()
	srv.HandleExecutionPayload(entities.SourceLibP2P, libFirst, slotTime+120)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleExecutionPayload(entities.SourceMumP2P, libFirst, slotTime+180)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	// A later copy on the same transport must not count again.
	srv.HandleExecutionPayload(entities.SourceLibP2P, libFirst, slotTime+200)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)

	require.Equal(t, libBefore+1, firstSeen(t, "execution_payload_first_seen_libp2p_total"))
	require.Equal(t, mumBefore, firstSeen(t, "execution_payload_first_seen_mump2p_total"))
	require.Equal(t, libArrivalBefore+1, histogramCount(t, "execution_payload_arrival_libp2p_ms"))
	require.Equal(t, mumArrivalBefore+1, histogramCount(t, "execution_payload_arrival_mump2p_ms"))

	const mumFirst = uint64(43)
	mumSlotTime := chainstate.SlotStartTime(mumFirst).UnixMilli()
	srv.HandleExecutionPayload(entities.SourceMumP2P, mumFirst, mumSlotTime+90)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, mumBefore+1, firstSeen(t, "execution_payload_first_seen_mump2p_total"))
	require.Equal(t, libBefore+1, firstSeen(t, "execution_payload_first_seen_libp2p_total"))

	// A block already tracked for the slot must not hide the envelope first-seen count.
	const afterBlock = uint64(44)
	afterSlotTime := chainstate.SlotStartTime(afterBlock).UnixMilli()
	srv.HandleBeaconBlock(entities.SourceLibP2P, afterBlock, 1, 1024, afterSlotTime+50, "", "peer")
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleExecutionPayload(entities.SourceMumP2P, afterBlock, afterSlotTime+140)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, mumBefore+2, firstSeen(t, "execution_payload_first_seen_mump2p_total"))
}

func histogramCount(t *testing.T, suffix string) uint64 {
	t.Helper()
	families, err := telemetry.CustomRegistry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if strings.HasSuffix(family.GetName(), suffix) {
			require.NotEmpty(t, family.Metric)
			return family.Metric[0].GetHistogram().GetSampleCount()
		}
	}
	t.Fatal(suffix + " is not registered")
	return 0
}

// An envelope arriving before the block creates the per-slot row; the later block must still
// fill GatewayPeerID/ValidatorIndex/BlockSize instead of leaving the envelope-created row bare.
func TestEnvelopeBeforeBlockKeepsBlockMetadata(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)
	const slot = uint64(60)

	srv.HandleExecutionPayload(entities.SourceLibP2P, slot, 3000) // envelope first
	srv.HandleBeaconBlock(entities.SourceLibP2P, slot, 7, 1234, 3100, "", "peerX")

	var got entities.LatencyComparator
	for {
		req, ok := bootstrap.TryBlockLatencyRequest(500 * time.Millisecond)
		if !ok {
			break
		}
		require.Equal(t, slot, req.Payload.BlockSlot)
		got = req.Payload
	}
	require.Equal(t, uint64(7), got.ValidatorIndex, "block metadata must survive an envelope-first row")
	require.Equal(t, uint64(1234), got.BlockSize)
	require.Equal(t, int64(3100), got.EthSeenAtMs)
	require.Equal(t, int64(3000), got.EnvelopeEthSeenAtMs)
}

func TestEnvelopeStreamSourceMetrics(t *testing.T) {
	srv, bootstrap, cfg := getTestSrv(t)
	telemetry.InitMetrics(t.Context(), test_utils.GetClean(t).Log, cfg)

	streamFirstBefore := firstSeen(t, "execution_payload_first_seen_stream_total")
	mumFirstBefore := firstSeen(t, "execution_payload_first_seen_mump2p_total")
	streamArrivalBefore := histogramCount(t, "execution_payload_arrival_stream_ms")
	mumArrivalBefore := histogramCount(t, "execution_payload_arrival_mump2p_ms")

	// Stream arrives first, then mump2p arrives later, then a duplicate stream arrives.
	// Both stream and mump2p must record their own arrival histogram sample once;
	// only stream counts as first-seen.
	const streamFirst = uint64(70)
	slotTime := chainstate.SlotStartTime(streamFirst).UnixMilli()
	srv.HandleExecutionPayload(entities.SourceStream, streamFirst, slotTime+100)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleExecutionPayload(entities.SourceMumP2P, streamFirst, slotTime+150)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleExecutionPayload(entities.SourceStream, streamFirst, slotTime+180)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)

	require.Equal(t, streamFirstBefore+1, firstSeen(t, "execution_payload_first_seen_stream_total"))
	require.Equal(t, mumFirstBefore, firstSeen(t, "execution_payload_first_seen_mump2p_total"))
	require.Equal(t, streamArrivalBefore+1, histogramCount(t, "execution_payload_arrival_stream_ms"))
	require.Equal(t, mumArrivalBefore+1, histogramCount(t, "execution_payload_arrival_mump2p_ms"))

	// Reverse order: mump2p arrives first, then stream arrives later.
	const mumFirst = uint64(71)
	mumSlotTime := chainstate.SlotStartTime(mumFirst).UnixMilli()
	srv.HandleExecutionPayload(entities.SourceMumP2P, mumFirst, mumSlotTime+80)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleExecutionPayload(entities.SourceStream, mumFirst, mumSlotTime+120)
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)

	require.Equal(t, streamFirstBefore+1, firstSeen(t, "execution_payload_first_seen_stream_total"))
	require.Equal(t, mumFirstBefore+1, firstSeen(t, "execution_payload_first_seen_mump2p_total"))
	require.Equal(t, streamArrivalBefore+2, histogramCount(t, "execution_payload_arrival_stream_ms"))
	require.Equal(t, mumArrivalBefore+2, histogramCount(t, "execution_payload_arrival_mump2p_ms"))
}
