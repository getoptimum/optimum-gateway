package gossipsub_gateway

import (
	"time"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	commonhash "github.com/getoptimum/optimum-common/pkg/hash"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/topics"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

// handleMessagesFromCL fetches messages from CL client and passes to mump2p nodes
func (s *Service) handleMessagesFromCL() {
	for msg := range s.clMessages {
		if !s.srvForkMgr.TopicSupported(msg.Topic) {
			continue
		}
		start := time.Now()
		telemetry.RecordCLMessageAt()
		l := s.log.With(
			logger.WithString("source", entities.SourceLibP2P.String()),
			logger.WithInt("size", len(msg.Message)),
			logger.WithString("message_id", msg.MessageID),
			logger.WithTopic(msg.Topic),
		)
		meta := topics.TopicMetaFor(msg.Topic)
		switch {
		case meta.IsBeaconBlock():
			s.processCLBeaconBlock(l, msg)
		case meta.IsExecutionPayload():
			s.processCLExecutionPayload(l, msg)
		case meta.IsAttestation():
			s.processCLAttestation(l, msg, meta)
		}
		telemetry.RecordProcessingTime("cl_processing", time.Since(start))
	}
}

func (s *Service) processCLBeaconBlock(l logger.AppLogger, msg *entities.CLMessage) {
	slot, status := s.processBeaconBlockArrival(l, msg.Topic, msg.Message, time.Now().UnixMilli(), entities.SourceLibP2P, "", msg.ReceivedFrom)
	if status != arrivalFresh {
		return
	}
	// record arrival before dedup so latency is captured even if mump2p delivered it first
	if s.isDuplicateMessage(msg.Message) {
		return
	}
	if s.nodeMumP2P == nil {
		return
	}
	if publishedAt := s.publishRawToMum(l, msg.Topic, msg.Message); publishedAt > 0 && slot > 0 {
		s.srvBootstrapper.RecordMumPublishedAt(slot, publishedAt)
	}
}

// Returns the publish time, or 0 on failure, so the caller can mark the slot publisher.
func (s *Service) publishRawToMum(l logger.AppLogger, topic string, data []byte) int64 {
	publishedAt := time.Now().UnixMilli()
	if err := s.nodeMumP2P.PublishMessage(s.ctx, topic, data); err != nil {
		telemetry.IncreaseBadMessagesToMum()
		l.Error("failed to publish message to mump2p node", err)
		return 0
	}
	// Count only messages actually published.
	telemetry.MumP2PTotalMessagesInc(topic)
	s.statSendMum.Upsert(topic, func(curVal int) int {
		return curVal + 1
	}, 1)
	return publishedAt
}

// PublishStreamBlock publishes a block pushed over the stream API to mump2p and,
// when allowed, to the CL. Publish errors are logged and counted; the outcome stays accepted.
func (s *Service) PublishStreamBlock(data []byte) telemetry.StreamPublishOutcome {
	topic := topics.BuildFullTopic(s.srvForkMgr.ActiveDigest(), utils.BeaconBlockBase)
	l := s.log.With(
		logger.WithString("source", entities.SourceStream.String()),
		logger.WithString("topic", topic),
		logger.WithInt("size", len(data)),
	)
	slot, status := s.processBeaconBlockArrival(l, topic, data, time.Now().UnixMilli(), entities.SourceStream, "", "")
	switch status {
	case arrivalInvalid:
		return telemetry.StreamPublishInvalid
	case arrivalStale:
		return telemetry.StreamPublishStale
	}
	if s.isDuplicateMessage(data) {
		return telemetry.StreamPublishDuplicate
	}
	if s.nodeMumP2P != nil {
		if publishedAt := s.publishRawToMum(l, topic, data); publishedAt > 0 && slot > 0 {
			s.srvBootstrapper.RecordMumPublishedAt(slot, publishedAt)
		}
	}
	if err := s.forwardToCL(l, topics.TopicBeaconBlock, topic, data, slot, false); err != nil {
		telemetry.IncreaseBadMessagesToCL()
		l.Error("failed to publish streamed block to CL", err)
	}
	return telemetry.StreamPublishAccepted
}

func (s *Service) processCLAttestation(l logger.AppLogger, msg *entities.CLMessage, meta *topics.TopicMeta) {
	if s.isDuplicateMessage(msg.Message) {
		return
	}

	if !s.srvMsgRouter.ShouldForwardMessageToMumP2P(l, meta.Kind, msg.Topic, msg.Message) {
		return
	}

	s.aggregatorMessages.Enqueue(msg.Topic, meta, msg.Message)
}

// handleMessagesFromMumP2PNode fetches messages from mump2p nodes and passes to CL client
func (s *Service) handleMessagesFromMumP2PNode() {
	for msg := range s.mumP2PMessages {
		if !s.srvForkMgr.TopicSupported(msg.Topic) {
			continue
		}
		start := time.Now()
		if msg.SourceNodeID != s.nodeMumP2PStr { // an echo of our own publish does not prove mump2p is alive
			telemetry.RecordMumMessageAt()
		}
		l := s.log.With(
			logger.WithTopic(msg.Topic),
			logger.WithInt("size", len(msg.Message)),
			logger.WithString("message_id", msg.MessageID),
			logger.WithString("source_node_id", msg.SourceNodeID),
			logger.WithString("source", entities.SourceMumP2P.String()),
		)
		s.processMumP2PMessage(l, msg)
		telemetry.RecordProcessingTime("mump2p_processing", time.Since(start))
	}
}

func (s *Service) processMumP2PMessage(l logger.AppLogger, msg *commonentities.P2PMessage) {
	messageFromSelf := msg.SourceNodeID == s.nodeMumP2PStr
	if messageFromSelf && s.cfg.GetSkipMessagesFromSelf() {
		return // skip messages from ourselves
	}

	meta := topics.TopicMetaFor(msg.Topic)
	// block measure goes before rejecting self messages: otherwise we send a message,
	// nobody sends it back (we already have it) and we lose the propagation latency sample.
	var slot uint64
	switch {
	case meta.IsBeaconBlock():
		var status arrivalStatus
		slot, status = s.processBeaconBlockArrival(l, msg.Topic, msg.Message, time.Now().UnixMilli(), entities.SourceMumP2P, msg.SourceNodeID, msg.UpstreamPeerID)
		if status != arrivalFresh {
			return
		}
	case meta.IsExecutionPayload():
		// before self/dedup so a node that saw it on libp2p first still stamps mump2p arrival
		var status arrivalStatus
		slot, status = s.measureExecutionPayloadArrival(l, msg.Topic, entities.SourceMumP2P, msg.Message)
		if status != arrivalFresh {
			return
		}
	}

	if messageFromSelf {
		return
	}
	if s.isDuplicateMessage(msg.Message) {
		return
	}

	switch {
	case meta.IsBeaconBlock():
		s.processMumP2PBeaconBlock(l, msg, slot)
	case meta.IsExecutionPayload():
		s.processMumP2PExecutionPayload(l, msg, slot)
	case msg.Topic == mumP2PAggregatedMessagesTopic:
		s.handleAggregatedMessages(l, msg)
	}
}

func (s *Service) processMumP2PBeaconBlock(l logger.AppLogger, msg *commonentities.P2PMessage, slot uint64) {
	if err := s.forwardToCL(l, topics.TopicBeaconBlock, msg.Topic, msg.Message, slot, true); err != nil {
		telemetry.IncParseSSZError(msg.Topic, entities.SourceMumP2P)
		telemetry.IncreaseBadMessagesToCL()
		l.Error("failed to publish message to CL", err)
	}
}

// forwardToCL publishes a message to the CL unless propagation is disabled or the router declines it.
func (s *Service) forwardToCL(l logger.AppLogger, kind topics.TopicKind, topic string, data []byte, slot uint64, recordHealth bool) error {
	if s.propagationDisabled(l) || !s.srvMsgRouter.ShouldForwardMessageToCLP2P(kind, slot, data) {
		return nil
	}
	return s.publishToCLTopic(data, topic, recordHealth)
}

// propagationDisabled reports the dynamic-config switch that stops mump2p -> CL forwarding
// (CL -> mump2p is never gated) and keeps the propagation_state gauge current.
func (s *Service) propagationDisabled(l logger.AppLogger) bool {
	enabled := s.cfg.PropagationEnabled()
	telemetry.SetPropagationState(enabled)
	if !enabled {
		l.Debug("skip message since propagation is disabled")
	}
	return !enabled
}

// publishToCLTopic publishes to a subscribed CL topic; recordHealth stamps cl_health after a real publish.
func (s *Service) publishToCLTopic(data []byte, topic string, recordHealth bool) error {
	tp, ok := s.libP2PTopics.Load(topic)
	if !ok {
		return nil
	}
	if err := tp.Publish(s.ctx, data); err != nil {
		return err
	}
	if recordHealth {
		telemetry.RecordCLMessageAt()
	}
	telemetry.CLTotalMessagesInc(topic)
	s.statSendLib.Upsert(topic, func(curVal int) int {
		return curVal + 1
	}, 1)
	return nil
}

// isDuplicateMessage checks if a message has already been processed.
// Returns true if duplicate, false if new. Automatically caches new messages.
// we use XXHash to generate a unique hash for the message
// we do not need strong cryptographic hash here, just a fast and unique identifier
// hash is used in time ~1-2minute, so no collisions are expected
func (s *Service) isDuplicateMessage(message []byte) bool {
	return !s.messagesMap.PutIfNotExists(commonhash.XXHash(message), struct{}{})
}
