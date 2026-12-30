package bootstrapper

import (
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

// blockArrival carries a beacon block observation off the gateway forwarding
// path so the latency comparator is composed by a background worker.
type blockArrival struct {
	source          entities.Source
	slot            uint64
	proposerIndex   uint64
	blockSize       uint64
	recvAt          int64
	originGatewayID string
	upstreamPeerID  string
	publishedAt     int64
	isEnvelope      bool // Gloas execution_payload envelope arrival/publish, not a block
}

func (s *Service) bgHandleBlockEvents() {
	for ev := range s.blockEvents {
		switch {
		case ev.isEnvelope && ev.publishedAt > 0:
			s.composeEnvelopePublishTelemetry(ev)
		case ev.isEnvelope:
			s.composeEnvelopeTelemetry(ev)
		case ev.publishedAt > 0:
			s.composePublishTelemetry(ev)
		default:
			s.composeBlockTelemetry(ev)
		}
	}
}

// RecordMumPublishedAt shares the blockEvents queue with HandleBeaconBlock so the
// libp2p arrival that triggered the publish is always composed first.
func (s *Service) RecordMumPublishedAt(slot uint64, publishedAt int64) {
	if !s.cfg.TelemetryEnable || slot == 0 {
		return
	}
	s.enqueueBlockEvent(&blockArrival{slot: slot, publishedAt: publishedAt})
}

// newSlotRow is the base per-slot row shared by block, publish and envelope telemetry.
func (s *Service) newSlotRow(slot uint64) *entities.LatencyComparator {
	return &entities.LatencyComparator{
		GatewayID: s.cfg.GatewayID,
		ChainID:   s.srvForkMgr.AppChainID(),
		BlockSlot: slot,
		SlotTime:  chainstate.SlotStartTime(slot).UnixMilli(),
	}
}

// composePublishTelemetry marks the publish as this gateway's mump2p first-seen,
// so a later copy from another publisher cannot set t_mum_seen.
func (s *Service) composePublishTelemetry(ev *blockArrival) {
	created := s.newSlotRow(ev.slot)
	created.MumPublishedAtMs = ev.publishedAt
	created.MumSeenAtMs = ev.publishedAt
	s.trackedSlots.Upsert(ev.slot, func(value *entities.LatencyComparator) *entities.LatencyComparator {
		value.ChainID = s.srvForkMgr.AppChainID()
		value.MumPublishedAtMs = ev.publishedAt
		if value.MumSeenAtMs == 0 {
			value.MumSeenAtMs = ev.publishedAt
		}
		return value
	}, created)
	s.enqueueBlockLatencyExport(ev.slot)
}

// HandleBeaconBlock records a beacon block observation without blocking the
// caller's forwarding path; the latency comparator is composed asynchronously
// by bgHandleBlockEvents.
func (s *Service) HandleBeaconBlock(
	source entities.Source,
	slot,
	proposerIndex,
	blockSize uint64,
	recvAt int64,
	originGatewayID,
	upstreamPeerID string,
) {
	if !s.cfg.TelemetryEnable {
		return
	}
	s.enqueueBlockEvent(&blockArrival{
		source:          source,
		slot:            slot,
		proposerIndex:   proposerIndex,
		blockSize:       blockSize,
		recvAt:          recvAt,
		originGatewayID: originGatewayID,
		upstreamPeerID:  upstreamPeerID,
	})
}

func (s *Service) enqueueBlockEvent(ev *blockArrival) {
	if s.startedAtMs > 0 && chainstate.SlotStartTime(ev.slot).UnixMilli() < s.startedAtMs {
		return
	}
	select {
	case s.blockEvents <- ev:
	default:
		s.log.Debug("blockEvents is full, skipping block latency telemetry", logger.WithUint64("slot", ev.slot))
	}
}

func (s *Service) composeBlockTelemetry(ev *blockArrival) {
	created := s.newSlotRow(ev.slot)
	created.GatewayPeerID = s.nodeMumP2PStr
	created.ValidatorIndex = ev.proposerIndex
	created.BlockSize = ev.blockSize
	switch ev.source {
	case entities.SourceMumP2P:
		created.MumSeenAtMs = ev.recvAt // mark time when we received block from mump2p
		created.OriginGatewayID = ev.originGatewayID
		created.UpstreamPeerID = ev.upstreamPeerID
		// Record routing information for hop-by-hop latency analysis
		telemetry.RecordBlockPathArrival(true, ev.recvAt, created.SlotTime, ev.originGatewayID, ev.upstreamPeerID)
	case entities.SourceStream:
		// Push counts as mump2p arrival time; peer fields stay empty and no path metric (ADR-0011).
		created.MumSeenAtMs = ev.recvAt
	case entities.SourceLibP2P:
		created.EthSeenAtMs = ev.recvAt // mark time when we received block from libp2p
		created.EthUpstreamPeerID = ev.upstreamPeerID
		// Record routing information for hop-by-hop latency analysis
		telemetry.RecordBlockPathArrival(false, ev.recvAt, created.SlotTime, "", ev.upstreamPeerID)
	}
	// First block for the slot even if an envelope created the row first (no block timing yet).
	firstBlockForSlot := true
	s.trackedSlots.Upsert(ev.slot, func(value *entities.LatencyComparator) *entities.LatencyComparator {
		firstBlockForSlot = value.EthSeenAtMs == 0 && value.MumSeenAtMs == 0
		value.ChainID = s.srvForkMgr.AppChainID()
		// Backfill block metadata an envelope- or publish-created row lacks.
		if value.GatewayPeerID == "" {
			value.GatewayPeerID = s.nodeMumP2PStr
		}
		if value.ValidatorIndex == 0 {
			value.ValidatorIndex = ev.proposerIndex
		}
		if value.BlockSize == 0 {
			value.BlockSize = ev.blockSize
		}
		switch ev.source {
		case entities.SourceLibP2P:
			if value.EthSeenAtMs == 0 {
				value.EthSeenAtMs = ev.recvAt
				value.EthUpstreamPeerID = ev.upstreamPeerID
			}
		case entities.SourceStream:
			if value.MumSeenAtMs == 0 {
				value.MumSeenAtMs = ev.recvAt
			}
		case entities.SourceMumP2P:
			// Publish sets t_mum_seen with no peer, so the first copy still fills the peer.
			if value.UpstreamPeerID == "" {
				if value.MumSeenAtMs == 0 {
					value.MumSeenAtMs = ev.recvAt
				}
				value.OriginGatewayID = ev.originGatewayID
				value.UpstreamPeerID = ev.upstreamPeerID
			}
		}
		return value
	}, created)
	if firstBlockForSlot {
		telemetry.IncBlocksFirstSeen(ev.source)
	}
	s.enqueueBlockLatencyExport(ev.slot)
}
