package bootstrapper

import (
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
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
	created := &entities.LatencyComparator{
		GatewayID: s.cfg.GatewayID,
		ChainID:   s.srvForkMgr.AppChainID(),
		BlockSlot: ev.slot,
		SlotTime:  chainstate.SlotStartTime(ev.slot).UnixMilli(),
	}
	switch ev.source {
	case entities.SourceLibP2P:
		created.EnvelopeEthSeenAtMs = ev.recvAt
	case entities.SourceMumP2P, entities.SourceStream:
		created.EnvelopeMumSeenAtMs = ev.recvAt
	}
	s.trackedSlots.Upsert(ev.slot, func(value *entities.LatencyComparator) *entities.LatencyComparator {
		value.ChainID = s.srvForkMgr.AppChainID()
		switch ev.source {
		case entities.SourceLibP2P:
			if value.EnvelopeEthSeenAtMs == 0 {
				value.EnvelopeEthSeenAtMs = ev.recvAt
			}
		case entities.SourceMumP2P, entities.SourceStream:
			if value.EnvelopeMumSeenAtMs == 0 {
				value.EnvelopeMumSeenAtMs = ev.recvAt
			}
		}
		return value
	}, created)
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
