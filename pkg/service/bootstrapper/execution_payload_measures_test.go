package bootstrapper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-gateway/pkg/entities"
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
