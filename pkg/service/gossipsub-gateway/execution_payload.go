package gossipsub_gateway

import (
	"fmt"
	"strconv"
	"time"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	commonhash "github.com/getoptimum/optimum-common/pkg/hash"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/topics"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

const (
	directionCL     = "cl"
	directionMumP2P = "mump2p"
	directionStream = "stream" // arrival log only: a push from a stream client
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

// measureExecutionPayloadArrival records arrival telemetry (even if stale) and reports the
// envelope slot and freshness. Undecodable envelopes fail open (0, arrivalFresh) so a future
// fork SSZ layout change does not drop traffic. Call before dedup so losing copies still count.
func (s *Service) measureExecutionPayloadArrival(l logger.AppLogger, topic string, source entities.Source, msg []byte) (uint64, arrivalStatus) {
	recvAt := time.Now().UnixMilli()
	slot, err := consensus.DecodeExecutionPayloadEnvelopeSlot(msg)
	if err != nil {
		telemetry.IncParseSSZError(topic, source)
		l.Error("failed to decode execution_payload envelope slot", err)
		return 0, arrivalFresh
	}
	s.srvBootstrapper.HandleExecutionPayload(source, slot, recvAt)

	currentSlot := chainstate.CurrentSlot(time.Now())
	diff := utils.DiffUint64(slot, currentSlot)
	s.emitEnvelope(topic, source, msg, slot, recvAt, diff > staleSlotThreshold)
	if diff > staleSlotThreshold {
		l.Info("stale_data, skipping publish of execution_payload",
			logger.WithUint64("slot", slot),
			logger.WithUint64("current_slot", currentSlot),
			logger.WithUint64("diff", diff),
		)
		return slot, arrivalStale
	}
	return slot, arrivalFresh
}

// emitEnvelope streams one envelope observation, stale flagged as for blocks, once per source and payload.
func (s *Service) emitEnvelope(topic string, source entities.Source, msg []byte, slot uint64, recvAt int64, stale bool) {
	if s.streamHub == nil {
		return
	}
	key := fmt.Sprintf("%s|%s|%s", streamhub.KindEnvelope, source, executionPayloadHash(msg))
	dup := false // Upsert calls fn under the shard lock only for a live key: an atomic check-and-insert
	s.streamDedup.Upsert(key, func(v struct{}) struct{} { dup = true; return v }, struct{}{})
	if dup {
		return
	}
	s.streamHub.Emit(&streamhub.BlockEvent{
		Kind:           streamhub.KindEnvelope,
		Slot:           slot,
		BlockSizeBytes: uint64(len(msg)),
		Topic:          topic,
		Source:         source,
		ReceivedAtMs:   recvAt,
		GatewayID:      s.cfg.GatewayID,
		ForkDigest:     s.srvForkMgr.ActiveDigest(),
		Stale:          stale,
		Raw:            msg,
	})
}

const maxInFlightEnvelopeDecodes = 8

// measureExecutionPayloadAsync decodes the envelope slot off the pubsub callback path
// for duplicate libp2p copies (which never forward) and feeds bootstrapper telemetry.
func (s *Service) measureExecutionPayloadAsync(l logger.AppLogger, topic string, source entities.Source, msg []byte, recvAt int64) {
	if s.srvBootstrapper == nil || s.cfg == nil || !s.cfg.TelemetryEnable || s.envelopeDecodeSem == nil {
		return
	}
	select {
	case s.envelopeDecodeSem <- struct{}{}:
	default:
		return
	}
	go func() {
		defer func() { <-s.envelopeDecodeSem }()
		slot, err := consensus.DecodeExecutionPayloadEnvelopeSlot(msg)
		if err != nil {
			telemetry.IncParseSSZError(topic, source)
			l.Error("failed to decode execution_payload envelope slot", err)
			return
		}
		s.srvBootstrapper.HandleExecutionPayload(source, slot, recvAt)
	}()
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
	slot, status := s.measureExecutionPayloadArrival(l, msg.Topic, entities.SourceLibP2P, msg.Message)
	if status != arrivalFresh {
		return
	}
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

// PublishStreamEnvelope publishes an envelope pushed by a stream client, as processCLExecutionPayload does
// for the CL's, except that one that does not decode is refused rather than forwarded.
func (s *Service) PublishStreamEnvelope(data []byte) telemetry.StreamPublishOutcome {
	topic := topics.BuildFullTopic(s.srvForkMgr.ActiveDigest(), utils.ExecutionPayloadBase)
	l := s.log.With(
		logger.WithString("source", entities.SourceStream.String()),
		logger.WithString("topic", topic),
		logger.WithInt("size", len(data)),
	)
	// A fork without the execution_payload topic would drop the push silently, so refuse it.
	if !s.srvForkMgr.TopicSupported(topic) {
		l.Info("refusing streamed execution_payload, topic not active on this fork")
		return telemetry.StreamPublishInvalid
	}
	// Counted as an invalid push only, not as a network skip.
	if len(data) > consensus.MaxCompressedGossipSize() {
		l.Info("refusing streamed execution_payload over the publish budget", logger.WithInt("limit", consensus.MaxCompressedGossipSize()))
		return telemetry.StreamPublishInvalid
	}
	if _, err := consensus.DecodeExecutionPayloadEnvelopeSlot(data); err != nil {
		telemetry.IncParseSSZError(topic, entities.SourceStream)
		l.Error("refusing streamed execution_payload that does not decode", err)
		return telemetry.StreamPublishInvalid
	}
	logExecutionPayloadArrival(l, directionStream, data, logger.WithString("source", entities.SourceStream.String()), logger.WithTopic(topic))
	slot, status := s.measureExecutionPayloadArrival(l, topic, entities.SourceStream, data)
	if status != arrivalFresh {
		return telemetry.StreamPublishStale
	}
	if s.isDuplicateMessage(data) {
		return telemetry.StreamPublishDuplicate
	}
	if s.nodeMumP2P != nil {
		if publishedAt := s.publishRawToMum(l, topic, data); publishedAt > 0 && slot > 0 {
			s.srvBootstrapper.RecordEnvelopeMumPublishedAt(slot, publishedAt)
		}
	}
	if err := s.forwardToCL(l, topics.TopicExecutionPayload, topic, data, slot, false); err != nil {
		telemetry.IncreaseBadMessagesToCL()
		l.Error("failed to publish streamed execution payload to CL", err)
	}
	return telemetry.StreamPublishAccepted
}

func (s *Service) processMumP2PExecutionPayload(l logger.AppLogger, msg *commonentities.P2PMessage, messageFromSelf bool) {
	if len(msg.Message) > consensus.MaxCompressedGossipSize() {
		// Propagation off or self-echo would not have forwarded it, so it is not a skip.
		if !messageFromSelf && !s.isDuplicateMessage(msg.Message) && !s.propagationDisabled(l) {
			noteExecutionPayloadSkipped(l, msg.Message, directionCL)
		}
		return
	}
	// Measure before self/dedup so a node that saw libp2p first still stamps mump2p arrival.
	slot, status := s.measureExecutionPayloadArrival(l, msg.Topic, entities.SourceMumP2P, msg.Message)
	if status != arrivalFresh || messageFromSelf || s.isDuplicateMessage(msg.Message) {
		return
	}
	// The arrival was logged at receive, before the queue. This counts the first copy.
	telemetry.ObserveExecutionPayload(directionMumP2P, len(msg.Message))
	if err := s.forwardToCL(l, topics.TopicExecutionPayload, msg.Topic, msg.Message, slot, true); err != nil {
		telemetry.IncreaseBadMessagesToCL()
		l.Error("failed to publish execution payload to CL", err)
	}
}
