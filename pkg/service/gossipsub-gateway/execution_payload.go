package gossipsub_gateway

import (
	"strconv"
	"time"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	commonhash "github.com/getoptimum/optimum-common/pkg/hash"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/topics"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

const (
	directionCL     = "cl"
	directionMumP2P = "mump2p"
)

// noteExecutionPayloadSkipped counts an envelope that was not published.
// direction is the side the publish would have gone to.
func noteExecutionPayloadSkipped(l logger.AppLogger, msg []byte, direction string) {
	telemetry.IncExecutionPayloadSkipped(direction)
	l.Info("skipping execution_payload, larger than the publish budget",
		logger.WithInt("size", len(msg)),
		logger.WithInt("limit", consensus.MaxCompressedGossipSize()),
		logger.WithString("direction", direction),
	)
}

// executionPayloadHash is the same on the libp2p and mump2p lines and on every
// gateway, since both paths carry the same compressed bytes.
func executionPayloadHash(msg []byte) string {
	return strconv.FormatUint(commonhash.XXHash(msg), 16)
}

// logExecutionPayloadArrival records one observation of an envelope. Every
// copy is logged, including the one that loses the race, so a same-hub
// libp2p versus mump2p delta exists for every slot.
func logExecutionPayloadArrival(l logger.AppLogger, direction string, msg []byte, fields ...logger.Field) {
	l.Info("execution_payload arrived", append([]logger.Field{
		logger.WithInt64("received_at_ms", time.Now().UnixMilli()),
		logger.WithString("direction", direction),
		logger.WithString("payload_hash", executionPayloadHash(msg)),
		logger.WithInt("size", len(msg)),
	}, fields...)...)
}

// logMumP2PExecutionPayloadArrival stamps a mesh copy as it leaves the mump2p
// node, before the mumP2PMessages queue it shares with blocks and aggregates.
func (s *Service) logMumP2PExecutionPayloadArrival(msg *commonentities.P2PMessage) {
	if msg == nil || msg.SourceNodeID == s.nodeMumP2PStr || !utils.IsExecutionPayloadTopic(msg.Topic) {
		return
	}
	if len(msg.Message) > consensus.MaxCompressedGossipSize() {
		return
	}
	logExecutionPayloadArrival(s.log, directionMumP2P, msg.Message,
		logger.WithString("source", entities.SourceMumP2P.String()),
		logger.WithTopic(msg.Topic),
		logger.WithString("message_id", msg.MessageID),
		logger.WithString("source_node_id", msg.SourceNodeID),
	)
}

// Returns the slot, or 0 if undecodable. Call before dedup so the losing-transport copy still counts.
func (s *Service) measureExecutionPayloadArrival(l logger.AppLogger, topic string, source entities.Source, msg []byte) uint64 {
	recvAt := time.Now().UnixMilli()
	meta, err := consensus.DecodeExecutionPayloadEnvelopeMeta(msg)
	if err != nil {
		telemetry.IncParseSSZError(topic, source)
		l.Error("failed to decode execution_payload envelope slot", err)
		return 0
	}
	s.srvBootstrapper.HandleExecutionPayload(source, meta.Slot, recvAt)
	return meta.Slot
}

// processCLExecutionPayload forwards a consensus-client envelope into the mesh.
// Every gateway type does this, including relay. The message router is not
// consulted, matching beacon blocks.
func (s *Service) processCLExecutionPayload(l logger.AppLogger, msg *entities.CLMessage) {
	if len(msg.Message) > consensus.MaxCompressedGossipSize() {
		noteExecutionPayloadSkipped(l, msg.Message, directionMumP2P)
		return
	}
	// Measure arrival before dedup so latency is captured even if mump2p delivered it first.
	slot := s.measureExecutionPayloadArrival(l, msg.Topic, entities.SourceLibP2P, msg.Message)
	// The arrival is logged by executionPayloadTracer. Only the first copy is
	// counted and published.
	if s.isDuplicateMessage(msg.Message) {
		return
	}
	telemetry.ObserveExecutionPayload(directionCL, len(msg.Message))
	if s.nodeMumP2P == nil {
		return
	}
	publishedAt := s.publishRawToMum(l, msg.Topic, msg.Message)
	if publishedAt > 0 && slot > 0 {
		s.srvBootstrapper.RecordEnvelopeMumPublishedAt(slot, publishedAt)
	}
}

func (s *Service) processMumP2PExecutionPayload(l logger.AppLogger, msg *commonentities.P2PMessage) {
	if len(msg.Message) > consensus.MaxCompressedGossipSize() {
		// Propagation off would not have forwarded it, so it is not a skip.
		if !s.propagationDisabled(l) {
			noteExecutionPayloadSkipped(l, msg.Message, directionCL)
		}
		return
	}
	// The arrival was logged at receive, before the queue. This counts the first copy.
	telemetry.ObserveExecutionPayload(directionMumP2P, len(msg.Message))
	if err := s.forwardToCL(l, topics.TopicExecutionPayload, msg.Topic, msg.Message, 0, true); err != nil {
		telemetry.IncreaseBadMessagesToCL()
		l.Error("failed to publish execution payload to CL", err)
	}
}
