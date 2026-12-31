package bootstrapper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/service/bootstrapper"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
)

func TestRecordMumPublishedAtDoesNotBlock(t *testing.T) {
	srv, _, _ := getTestSrv(t)
	n := time.Now().Unix()
	for i := range uint64(1000) {
		srv.RecordMumPublishedAt(i, n)
	}
}

func TestRecordMumPublishedAt(t *testing.T) {
	srv, bootstrap, cfg := getTestSrv(t)

	cfg.TelemetryEnable = false
	srv.RecordMumPublishedAt(10, 111)
	bootstrap.AssertNoBlockLatencyRequest(t, 200*time.Millisecond)

	cfg.TelemetryEnable = true
	srv.RecordMumPublishedAt(0, 222)
	bootstrap.AssertNoBlockLatencyRequest(t, 200*time.Millisecond)

	srv.RecordMumPublishedAt(42, 333)
	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Contains(t, req.Authorization, "Bearer ")
	require.Equal(t, cfg.GatewayID, req.Payload.GatewayID)
	require.Equal(t, uint64(42), req.Payload.BlockSlot)
	require.Equal(t, chainstate.SlotStartTime(42).UnixMilli(), req.Payload.SlotTime)
	require.Equal(t, int64(333), req.Payload.MumPublishedAtMs)

	srv.RecordMumPublishedAt(42, 444)
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, uint64(42), req.Payload.BlockSlot)
	require.Equal(t, int64(444), req.Payload.MumPublishedAtMs)
}

func TestBlockLatencyExportEmitsLatestSameSlotValue(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)

	const slot = uint64(128)
	srv.RecordMumPublishedAt(slot, 100)
	srv.RecordMumPublishedAt(slot, 200)
	srv.RecordMumPublishedAt(slot, 300)

	var last int64
	seen := 0
	for {
		req, ok := bootstrap.TryBlockLatencyRequest(500 * time.Millisecond)
		if !ok {
			break
		}
		require.Equal(t, slot, req.Payload.BlockSlot)
		require.GreaterOrEqual(t, req.Payload.MumPublishedAtMs, int64(100))
		require.LessOrEqual(t, req.Payload.MumPublishedAtMs, int64(300))
		last = req.Payload.MumPublishedAtMs
		seen++
	}
	require.GreaterOrEqual(t, seen, 1, "expected at least one emission")
	require.Equal(t, int64(300), last, "settled emission must carry the latest same-slot value")
}

func TestBlockLatencyExportRetriesThenRecovers(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)
	bootstrap.SetBlockLatencyStatus(521)

	const slot = uint64(700)
	srv.RecordMumPublishedAt(slot, 100)

	a1 := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, a1.Payload.BlockSlot)
	a2 := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, a2.Payload.BlockSlot)

	bootstrap.SetBlockLatencyStatus(0)
	req := bootstrap.WaitBlockLatencyRequest(t, 20*time.Second)
	require.Equal(t, slot, req.Payload.BlockSlot)
	bootstrap.AssertNoBlockLatencyRequest(t, 2500*time.Millisecond)
}

func TestBlockLatencyExportTerminalResponseIsNotRetried(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)
	bootstrap.SetBlockLatencyStatus(400)

	const slot = uint64(800)
	srv.RecordMumPublishedAt(slot, 100)

	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, req.Payload.BlockSlot)
	bootstrap.AssertNoBlockLatencyRequest(t, 2500*time.Millisecond)
}

func TestMultiPublisherRace(t *testing.T) {
	const publishedAt = int64(1_000)
	for _, tc := range []struct {
		name       string
		copyAt     int64
		wantSeen   int64
		wantOrigin string
	}{
		{"other publisher's copy after own publish", 1_500, publishedAt, "origin-b"},
		{"other publisher's copy before own publish", 950, 950, "origin-b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, bootstrap, _ := getTestSrv(t)
			srv.SetGatewayPeerIDStr("self-peer")

			const slot = uint64(96)
			mumCopy := func() {
				srv.HandleBeaconBlock(entities.SourceMumP2P, slot, 77, 2048, tc.copyAt, "origin-b", "upstream-b")
			}
			srv.HandleBeaconBlock(entities.SourceLibP2P, slot, 77, 2048, 900, "", "upstream-lib")
			if tc.copyAt < publishedAt {
				mumCopy()
			}
			srv.RecordMumPublishedAt(slot, publishedAt)
			if tc.copyAt > publishedAt {
				mumCopy()
			}
			srv.HandleBeaconBlock(entities.SourceMumP2P, slot, 77, 2048, tc.copyAt+10, "origin-c", "upstream-c")

			req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
			for {
				next, ok := bootstrap.TryBlockLatencyRequest(500 * time.Millisecond)
				if !ok {
					break
				}
				req = next
			}
			require.Equal(t, int64(900), req.Payload.EthSeenAtMs)
			require.Equal(t, publishedAt, req.Payload.MumPublishedAtMs)
			require.Equal(t, tc.wantSeen, req.Payload.MumSeenAtMs)
			require.Equal(t, tc.wantOrigin, req.Payload.OriginGatewayID)
			require.Equal(t, "upstream-b", req.Payload.UpstreamPeerID)
			require.Equal(t, "self-peer", req.Payload.GatewayPeerID)
			require.Equal(t, uint64(77), req.Payload.ValidatorIndex)
			require.Equal(t, uint64(2048), req.Payload.BlockSize)
		})
	}
}

func TestHandleBeaconBlock(t *testing.T) {
	srv, bootstrap, cfg := getTestSrv(t)
	srv.SetGatewayPeerIDStr("self-peer")

	const slot = uint64(64)

	srv.HandleBeaconBlock(entities.SourceMumP2P, slot, 77, 2048, 1_000, "origin-a", "upstream-a")
	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Contains(t, req.Authorization, "Bearer ")
	require.Equal(t, cfg.GatewayID, req.Payload.GatewayID)
	require.Equal(t, "self-peer", req.Payload.GatewayPeerID)
	require.Equal(t, slot, req.Payload.BlockSlot)
	require.Equal(t, uint64(77), req.Payload.ValidatorIndex)
	require.Equal(t, uint64(2048), req.Payload.BlockSize)
	require.Equal(t, chainstate.SlotStartTime(slot).UnixMilli(), req.Payload.SlotTime)
	require.Equal(t, int64(1_000), req.Payload.MumSeenAtMs)
	require.Equal(t, "origin-a", req.Payload.OriginGatewayID)
	require.Equal(t, "upstream-a", req.Payload.UpstreamPeerID)

	srv.HandleBeaconBlock(entities.SourceLibP2P, slot, 77, 2048, 2_000, "", "upstream-lib")
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, req.Payload.BlockSlot)
	require.Equal(t, int64(1_000), req.Payload.MumSeenAtMs)
	require.Equal(t, int64(2_000), req.Payload.EthSeenAtMs)
	require.Equal(t, "upstream-lib", req.Payload.EthUpstreamPeerID)

	// A later duplicate from either source must not overwrite the first arrival.
	srv.HandleBeaconBlock(entities.SourceMumP2P, slot, 77, 2048, 3_000, "origin-b", "upstream-b")
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, req.Payload.BlockSlot)
	require.Equal(t, int64(1_000), req.Payload.MumSeenAtMs)
	require.Equal(t, "origin-a", req.Payload.OriginGatewayID)
	require.Equal(t, "upstream-a", req.Payload.UpstreamPeerID)

	srv.HandleBeaconBlock(entities.SourceLibP2P, slot, 77, 2048, 5_000, "", "upstream-lib-late")
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, req.Payload.BlockSlot)
	require.Equal(t, int64(2_000), req.Payload.EthSeenAtMs)
	require.Equal(t, "upstream-lib", req.Payload.EthUpstreamPeerID)
	require.Equal(t, int64(1_000), req.Payload.MumSeenAtMs)

	srv.HandleBeaconBlock(entities.SourceLibP2P, slot+1, 88, 4096, 4_000, "", "upstream-lib-first")
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot+1, req.Payload.BlockSlot)
	require.Equal(t, int64(4_000), req.Payload.EthSeenAtMs)
	require.Equal(t, "upstream-lib-first", req.Payload.EthUpstreamPeerID)
	require.Zero(t, req.Payload.MumSeenAtMs)
}

func TestHandleBeaconBlockStreamSource(t *testing.T) {
	srv, bootstrap, cfg := getTestSrv(t)
	telemetry.InitMetrics(t.Context(), test_utils.GetClean(t).Log, cfg)
	streamBefore := firstSeen(t, "blocks_first_seen_stream_total")
	mumBefore := firstSeen(t, "blocks_first_seen_mump2p_total")

	const pushFirst = uint64(96)
	srv.HandleBeaconBlock(entities.SourceStream, pushFirst, 5, 512, 1_000, "", "")
	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, streamBefore+1, firstSeen(t, "blocks_first_seen_stream_total"))
	require.Equal(t, mumBefore, firstSeen(t, "blocks_first_seen_mump2p_total"))
	require.Equal(t, pushFirst, req.Payload.BlockSlot)
	require.Equal(t, int64(1_000), req.Payload.MumSeenAtMs)
	require.Empty(t, req.Payload.OriginGatewayID)
	require.Empty(t, req.Payload.UpstreamPeerID)

	// A later mump2p copy keeps the push time and fills the peer fields.
	srv.HandleBeaconBlock(entities.SourceMumP2P, pushFirst, 5, 512, 2_000, "origin-a", "upstream-a")
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, int64(1_000), req.Payload.MumSeenAtMs)
	require.Equal(t, "origin-a", req.Payload.OriginGatewayID)
	require.Equal(t, "upstream-a", req.Payload.UpstreamPeerID)

	// A push after a mump2p copy changes nothing.
	const mumFirst = pushFirst + 1
	srv.HandleBeaconBlock(entities.SourceMumP2P, mumFirst, 5, 512, 3_000, "origin-b", "upstream-b")
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleBeaconBlock(entities.SourceStream, mumFirst, 5, 512, 4_000, "", "")
	req = bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, int64(3_000), req.Payload.MumSeenAtMs)
	require.Equal(t, "origin-b", req.Payload.OriginGatewayID)
	require.Equal(t, "upstream-b", req.Payload.UpstreamPeerID)
}

func TestHandleBeaconBlockStreamAfterLibP2P(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)

	const slot = uint64(112)
	srv.HandleBeaconBlock(entities.SourceLibP2P, slot, 5, 512, 1_000, "", "upstream-lib")
	bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	srv.HandleBeaconBlock(entities.SourceStream, slot, 5, 512, 2_000, "", "")
	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, int64(2_000), req.Payload.MumSeenAtMs)
	require.Empty(t, req.Payload.UpstreamPeerID)
	require.Equal(t, int64(1_000), req.Payload.EthSeenAtMs)
}

func TestSkipPreBootSlots(t *testing.T) {
	srv, bootstrap, _ := getTestSrv(t)
	const preBootSlot = uint64(100)
	bootstrapper.SetStartedAtMs(srv, chainstate.SlotStartTime(preBootSlot).UnixMilli()+1)

	srv.HandleBeaconBlock(entities.SourceMumP2P, preBootSlot, 1, 512, 1_000, "origin-a", "upstream-a")
	srv.HandleExecutionPayload(entities.SourceMumP2P, preBootSlot, 1_100)
	bootstrap.AssertNoBlockLatencyRequest(t, 200*time.Millisecond)

	const postBootSlot = preBootSlot + 1
	srv.HandleBeaconBlock(entities.SourceMumP2P, postBootSlot, 1, 512, 2_000, "origin-a", "upstream-a")
	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, postBootSlot, req.Payload.BlockSlot)
}

func TestStopFlushesPendingBlockLatency(t *testing.T) {
	t.Cleanup(bootstrapper.SetExportRetryWait(time.Hour))
	srv, bootstrap, _ := getTestSrv(t)

	const slot = uint64(200)
	srv.HandleBeaconBlock(entities.SourceMumP2P, slot, 9, 1024, 1_500, "origin-a", "upstream-a")
	require.Eventually(t, func() bool {
		return bootstrapper.PendingExportCount(srv) > 0
	}, time.Second, time.Millisecond)

	// Ticker is set to 1h, so nothing should be exported before Stop.
	bootstrap.AssertNoBlockLatencyRequest(t, 100*time.Millisecond)

	srv.Stop()
	req := bootstrap.WaitBlockLatencyRequest(t, 5*time.Second)
	require.Equal(t, slot, req.Payload.BlockSlot)
	require.Equal(t, int64(1_500), req.Payload.MumSeenAtMs)
}

func firstSeen(t *testing.T, suffix string) float64 {
	t.Helper()
	families, err := telemetry.CustomRegistry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if strings.HasSuffix(family.GetName(), suffix) {
			require.NotEmpty(t, family.Metric)
			return family.Metric[0].GetCounter().GetValue()
		}
	}
	t.Fatal(suffix + " is not registered")
	return 0
}
