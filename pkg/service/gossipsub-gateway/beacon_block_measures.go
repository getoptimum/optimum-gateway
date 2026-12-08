package gossipsub_gateway

import (
	"fmt"
	"time"

	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	chainstate "github.com/getoptimum/optimum-gateway/pkg/protocol/chain_state"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/service/streamhub"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

const staleSlotThreshold = 3 // max slots behind current before we skip forwarding the block

const streamDedupTTL = 30 * time.Second // how long a (source, slot, proposer, state_root) key is remembered

type arrivalStatus int

const (
	arrivalInvalid arrivalStatus = iota
	arrivalStale
	arrivalFresh
)

// processBeaconBlockArrival decodes a beacon block exactly once, hands the
// observation to the bootstrapper for asynchronous latency telemetry and reports
// the slot together with the arrival status (only fresh blocks are forwarded).
// Health is stamped only for libp2p or for mump2p from another node: our own
// echo and stream pushes do not prove the network is alive.
func (s *Service) processBeaconBlockArrival(
	l logger.AppLogger,
	topic string,
	msg []byte,
	recvAt int64,
	source entities.Source,
	originGatewayID,
	upstreamPeerID string,
) (slot uint64, status arrivalStatus) {
	if source == entities.SourceLibP2P || (source == entities.SourceMumP2P && originGatewayID != s.nodeMumP2PStr) {
		s.lastBlockReceivedAt.Store(recvAt)
		telemetry.SetLastBlockReceivedTimestamp(float64(recvAt) / 1000)
	}

	blockDecoded, err := consensus.DecodeBeaconBlockHeader(msg)
	if err != nil {
		telemetry.IncreaseBadMessages(source)
		telemetry.IncParseSSZError(topic, source)
		l.Error("failed to decode beacon block slot/proposer index", err)
		return 0, arrivalInvalid
	}
	telemetry.ObserveBeaconBlockSize(len(msg))

	s.srvBootstrapper.HandleBeaconBlock(source,
		blockDecoded.Header.Slot,
		blockDecoded.Header.ProposerIndex,
		uint64(len(msg)),
		recvAt,
		originGatewayID,
		upstreamPeerID,
	)
	l = l.With(logger.WithUint64("slot", blockDecoded.Header.Slot))

	// stale blocks are still measured above but not forwarded, to avoid polluting the mesh
	currentSlot := chainstate.CurrentSlot(time.Now())
	diff := utils.DiffUint64(blockDecoded.Header.Slot, currentSlot)
	stale := diff > staleSlotThreshold

	// Stream every observation, stale flagged rather than dropped (ADR-0011).
	// Collapse same-source re-encodings on (source, slot, proposer, state_root).
	if s.streamHub != nil {
		dedupKey := fmt.Sprintf("%s|%d|%d|%x", source,
			blockDecoded.Header.Slot, blockDecoded.Header.ProposerIndex, blockDecoded.Header.StateRoot)
		if _, dup := s.streamDedup.Get(dedupKey); !dup {
			s.streamDedup.Put(dedupKey, struct{}{})
			s.streamHub.Emit(&streamhub.BlockEvent{
				Slot:           blockDecoded.Header.Slot,
				ProposerIndex:  blockDecoded.Header.ProposerIndex,
				ParentRoot:     blockDecoded.Header.ParentRoot,
				StateRoot:      blockDecoded.Header.StateRoot,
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
	}

	if stale {
		l.Info("stale_data, skipping publish of beacon_block",
			logger.WithUint64("current_slot", currentSlot),
			logger.WithUint64("diff", diff),
		)
		return blockDecoded.Header.Slot, arrivalStale
	}

	l.Info("processing beacon_block", logger.WithString("hmr", time.Now().Format("15:04:05.000000")))
	return blockDecoded.Header.Slot, arrivalFresh
}
