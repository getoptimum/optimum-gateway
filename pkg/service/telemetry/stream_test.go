package telemetry

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecordStreamPublish(t *testing.T) {
	reg := initTestMetricsRegistry(t, initStreamMetrics)
	name := testMetricsNamespace + "_stream_publish_total"
	// Series exist at zero before the first push, so alerts on `denied` see them.
	require.Zero(t, metricByLabels(t, reg, name, map[string]string{"outcome": "denied"}).GetCounter().GetValue())

	RecordStreamPublish("accepted")
	RecordStreamPublish("accepted")
	RecordStreamPublish("denied")

	require.Equal(t, float64(2), metricByLabels(t, reg, name, map[string]string{"outcome": "accepted"}).GetCounter().GetValue())
	require.Equal(t, float64(1), metricByLabels(t, reg, name, map[string]string{"outcome": "denied"}).GetCounter().GetValue())
}
