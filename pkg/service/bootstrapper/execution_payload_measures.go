package bootstrapper

import (
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

func (s *Service) HandleExecutionPayload(source entities.Source, slot uint64, recvAt int64) {
	if !s.cfg.TelemetryEnable || slot == 0 {
		return
	}
	s.enqueueBlockEvent(&blockArrival{isEnvelope: true, source: source, slot: slot, recvAt: recvAt})
}

// RecordEnvelopeMumPublishedAt shares the blockEvents queue so the triggering libp2p arrival composes first.
func (s *Service) RecordEnvelopeMumPublishedAt(slot uint64, publishedAt int64) {
	if !s.cfg.TelemetryEnable || slot == 0 {
		return
	}
	s.enqueueBlockEvent(&blockArrival{isEnvelope: true, slot: slot, publishedAt: publishedAt})
}

func (s *Service) composeEnvelopeTelemetry(ev *blockArrival) {
	slotTime := chainstate.SlotStartTime(ev.slot).UnixMilli()
	created := &entities.LatencyComparator{
		GatewayID: s.cfg.GatewayID,
		ChainID:   s.srvForkMgr.AppChainID(),
		BlockSlot: ev.slot,
		SlotTime:  slotTime,
	}
	switch ev.source {
	case entities.SourceLibP2P:
		created.EnvelopeEthSeenAtMs = ev.recvAt
	case entities.SourceMumP2P, entities.SourceStream:
		created.EnvelopeMumSeenAtMs = ev.recvAt
	}
	// firstEnvelope is independent of the block row: an envelope can be the first
	// observation of a slot, or arrive after the block already created the row.
	firstEnvelope := true
	firstOnTransport := true
	s.trackedSlots.Upsert(ev.slot, func(value *entities.LatencyComparator) *entities.LatencyComparator {
		firstEnvelope = value.EnvelopeEthSeenAtMs == 0 && value.EnvelopeMumSeenAtMs == 0
		value.ChainID = s.srvForkMgr.AppChainID()
		switch ev.source {
		case entities.SourceLibP2P:
			if value.EnvelopeEthSeenAtMs == 0 {
				value.EnvelopeEthSeenAtMs = ev.recvAt
			} else {
				firstOnTransport = false
			}
		case entities.SourceMumP2P, entities.SourceStream:
			if value.EnvelopeMumSeenAtMs == 0 {
				value.EnvelopeMumSeenAtMs = ev.recvAt
			} else {
				firstOnTransport = false
			}
		}
		return value
	}, created)
	if firstOnTransport {
		telemetry.RecordExecutionPayloadArrival(ev.source, ev.recvAt, slotTime)
	}
	if firstEnvelope {
		telemetry.IncExecutionPayloadsFirstSeen(ev.source)
	}
	s.enqueueBlockLatencyExport(ev.slot)
}

// A later copy from another publisher must not overwrite this gateway's own publish time.
func (s *Service) composeEnvelopePublishTelemetry(ev *blockArrival) {
	s.trackedSlots.Upsert(ev.slot, func(value *entities.LatencyComparator) *entities.LatencyComparator {
		value.ChainID = s.srvForkMgr.AppChainID()
		value.EnvelopeMumPublishedAtMs = ev.publishedAt
		if value.EnvelopeMumSeenAtMs == 0 {
			value.EnvelopeMumSeenAtMs = ev.publishedAt
		}
		return value
	}, &entities.LatencyComparator{
		GatewayID:                s.cfg.GatewayID,
		ChainID:                  s.srvForkMgr.AppChainID(),
		BlockSlot:                ev.slot,
		SlotTime:                 chainstate.SlotStartTime(ev.slot).UnixMilli(),
		EnvelopeMumPublishedAtMs: ev.publishedAt,
		EnvelopeMumSeenAtMs:      ev.publishedAt,
	})
	s.enqueueBlockLatencyExport(ev.slot)
}
