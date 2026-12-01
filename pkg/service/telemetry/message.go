package telemetry

import (
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"

	commonmetrics "github.com/getoptimum/optimum-common/pkg/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
)

var (
	badMessage           *prometheus.CounterVec
	beaconBlockSizeBytes prometheus.Histogram

	badMsgToMum    atomic.Uint64
	badMsgToCL     atomic.Uint64
	badMsgToStream atomic.Uint64
)

func initMessageSizeMetrics() {
	badMessage = commonmetrics.NewCounterVec(
		"bad_messages_to_cl_total",
		subsystem,
		"Total number of bad messages sent to CL nodes",
		[]string{"direction"},
	)
	beaconBlockSizeBytes = commonmetrics.NewSimpleHistogram(
		"beacon_block_size_bytes",
		subsystem,
		"Size of received beacon block messages in bytes",
		prometheus.ExponentialBuckets(64, 2, 16),
	)
}

func ObserveBeaconBlockSize(sizeBytes int) {
	if enabledMetrics {
		beaconBlockSizeBytes.Observe(float64(sizeBytes))
	}
}

func IncreaseBadMessages(source entities.Source) {
	switch source {
	case entities.SourceMumP2P:
		IncreaseBadMessagesToMum()
	case entities.SourceLibP2P:
		IncreaseBadMessagesToCL()
	case entities.SourceStream:
		incBadMessage(&badMsgToStream, "stream")
	}
}

func incBadMessage(c *atomic.Uint64, dir string) {
	c.Add(1)
	if enabledMetrics {
		badMessage.WithLabelValues(dir).Inc()
	}
}

func IncreaseBadMessagesToMum() {
	incBadMessage(&badMsgToMum, "mum")
}

func GetBadMessagesToMum() uint64 {
	return badMsgToMum.Load()
}

func IncreaseBadMessagesToCL() {
	incBadMessage(&badMsgToCL, "cl")
}

func GetBadMessagesToStream() uint64 {
	return badMsgToStream.Load()
}

func GetBadMessagesToCL() uint64 {
	return badMsgToCL.Load()
}
