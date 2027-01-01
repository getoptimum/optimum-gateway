package telemetry

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-gateway/pkg/entities"
)

func TestIncreaseBadMessagesPerSource(t *testing.T) {
	reg := initTestMetricsRegistry(t, initMessageSizeMetrics)

	IncreaseBadMessages(entities.SourceStream)
	require.Equal(t, uint64(1), GetBadMessagesToStream())
	require.Zero(t, GetBadMessagesToMum())
	require.Zero(t, GetBadMessagesToCL())
	require.Equal(t, float64(1), metricByLabels(t, reg,
		testMetricsNamespace+"_"+testMetricsSubsystem+"_bad_messages_to_cl_total",
		map[string]string{labelDirection: "stream"},
	).GetCounter().GetValue())

	IncreaseBadMessages(entities.SourceMumP2P)
	IncreaseBadMessages(entities.SourceLibP2P)
	require.Equal(t, uint64(1), GetBadMessagesToMum())
	require.Equal(t, uint64(1), GetBadMessagesToCL())
	require.Equal(t, uint64(1), GetBadMessagesToStream())
}

func TestIncParseSSZErrorPerSource(t *testing.T) {
	GetCLSSZErrors()
	GetMumSSZErrors()
	GetStreamSSZErrors()

	IncParseSSZError("t", entities.SourceStream)
	require.Equal(t, map[string]uint64{"t": 1}, GetStreamSSZErrors())
	require.Empty(t, GetMumSSZErrors())
	require.Empty(t, GetCLSSZErrors())

	IncParseSSZError("t", entities.SourceMumP2P)
	IncParseSSZError("t", entities.SourceLibP2P)
	require.Equal(t, map[string]uint64{"t": 1}, GetMumSSZErrors())
	require.Equal(t, map[string]uint64{"t": 1}, GetCLSSZErrors())
	require.Empty(t, GetStreamSSZErrors())
}

func TestIncBlocksFirstSeenPerSource(t *testing.T) {
	initTestMetricsRegistry(t, initGatewayMetrics)

	IncBlocksFirstSeen(entities.SourceStream)
	require.Equal(t, 1.0, testutil.ToFloat64(blocksFirstSeenStream))
	require.Equal(t, 0.0, testutil.ToFloat64(blocksFirstSeenMumP2P))
	require.Equal(t, 0.0, testutil.ToFloat64(blocksFirstSeenLibP2P))

	IncBlocksFirstSeen(entities.SourceMumP2P)
	IncBlocksFirstSeen(entities.SourceLibP2P)
	require.Equal(t, 1.0, testutil.ToFloat64(blocksFirstSeenMumP2P))
	require.Equal(t, 1.0, testutil.ToFloat64(blocksFirstSeenLibP2P))
	require.Equal(t, 1.0, testutil.ToFloat64(blocksFirstSeenStream))
}

func TestExecutionPayloadMetricsPerSource(t *testing.T) {
	reg := initTestMetricsRegistry(t, initGatewayMetrics)

	IncExecutionPayloadsFirstSeen(entities.SourceStream)
	require.Equal(t, 1.0, testutil.ToFloat64(executionPayloadsFirstSeenStream))
	require.Equal(t, 0.0, testutil.ToFloat64(executionPayloadsFirstSeenMumP2P))
	require.Equal(t, 0.0, testutil.ToFloat64(executionPayloadsFirstSeenLibP2P))

	IncExecutionPayloadsFirstSeen(entities.SourceMumP2P)
	IncExecutionPayloadsFirstSeen(entities.SourceLibP2P)
	require.Equal(t, 1.0, testutil.ToFloat64(executionPayloadsFirstSeenMumP2P))
	require.Equal(t, 1.0, testutil.ToFloat64(executionPayloadsFirstSeenLibP2P))
	require.Equal(t, 1.0, testutil.ToFloat64(executionPayloadsFirstSeenStream))

	RecordExecutionPayloadArrival(entities.SourceStream, 1250, 1000)
	RecordExecutionPayloadArrival(entities.SourceMumP2P, 1300, 1000)
	RecordExecutionPayloadArrival(entities.SourceLibP2P, 1400, 1000)
	ObserveStreamArrivalLatency(250)

	for _, name := range []string{
		testMetricsNamespace + "_" + testMetricsSubsystem + "_execution_payload_arrival_stream_ms",
		testMetricsNamespace + "_" + testMetricsSubsystem + "_execution_payload_arrival_mump2p_ms",
		testMetricsNamespace + "_" + testMetricsSubsystem + "_execution_payload_arrival_libp2p_ms",
		testMetricsNamespace + "_" + testMetricsSubsystem + "_block_arrival_stream_ms",
	} {
		require.Equal(t, uint64(1), metricByLabels(t, reg, name, nil).GetHistogram().GetSampleCount(), name)
	}
}
