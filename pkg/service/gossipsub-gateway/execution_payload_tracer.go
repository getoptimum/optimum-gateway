package gossipsub_gateway

import (
	"slices"
	"strings"
	"sync"
	"time"

	libp2ppubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"

	commonhash "github.com/getoptimum/optimum-common/pkg/hash"
	"github.com/getoptimum/optimum-common/pkg/logger"
	"github.com/getoptimum/optimum-gateway/pkg/entities"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

const executionPayloadSeenCap = 64

// executionPayloadTopicSuffix is checked instead of utils.IsExecutionPayloadTopic
// because the tracer sees every libp2p message, including all attestation subnets.
var executionPayloadTopicSuffix = "/" + utils.ExecutionPayloadBase + "/ssz_snappy"

// executionPayloadTracer stamps every remote libp2p copy of an envelope inside
// pubsub. The first copy is logged at DeliverMessage: with StrictNoSign and no
// registered validators pubsub skips validation, so ValidateMessage never fires.
// Once the gateway has published the mesh copy to its CL, a later libp2p copy
// is a pubsub duplicate that never reaches handleSubscription; DuplicateMessage
// still sees it and invokes onDuplicate once per remote payload so losing libp2p
// arrivals are measured without racing clMessages or decoding later duplicates.
type executionPayloadTracer struct {
	log         logger.AppLogger
	selfID      peer.ID
	onDuplicate func(topic string, data []byte, recvAt int64)

	mu      sync.Mutex
	seen    [executionPayloadSeenCap]uint64
	seenIdx int
	seenLen int
}

var _ libp2ppubsub.RawTracer = (*executionPayloadTracer)(nil)

func (t *executionPayloadTracer) DeliverMessage(msg *libp2ppubsub.Message) {
	t.arrived(msg, true)
}

func (t *executionPayloadTracer) DuplicateMessage(msg *libp2ppubsub.Message) {
	t.arrived(msg, false)
}

func (t *executionPayloadTracer) arrived(msg *libp2ppubsub.Message, firstSeen bool) {
	topic := msg.GetTopic()
	if !strings.HasSuffix(topic, executionPayloadTopicSuffix) {
		return
	}
	recvAt := time.Now().UnixMilli()
	data := msg.GetData()
	logExecutionPayloadArrival(t.log, directionCL, data,
		logger.WithString("source", entities.SourceLibP2P.String()),
		logger.WithTopic(topic),
		logger.WithPeerID(msg.ReceivedFrom),
		logger.WithBool("first_seen", firstSeen),
	)
	if msg.ReceivedFrom == t.selfID || len(data) > consensus.MaxCompressedGossipSize() {
		return
	}
	if !t.markRemoteSeen(commonhash.XXHash(data)) {
		return
	}
	if !firstSeen && t.onDuplicate != nil {
		t.onDuplicate(topic, data, recvAt)
	}
}

func (t *executionPayloadTracer) markRemoteSeen(hash uint64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if slices.Contains(t.seen[:t.seenLen], hash) {
		return false
	}
	t.seen[t.seenIdx] = hash
	t.seenIdx = (t.seenIdx + 1) % len(t.seen)
	if t.seenLen < len(t.seen) {
		t.seenLen++
	}
	return true
}

func (t *executionPayloadTracer) AddPeer(peer.ID, protocol.ID)                {}
func (t *executionPayloadTracer) RemovePeer(peer.ID)                          {}
func (t *executionPayloadTracer) OnNewOutboundStream(peer.ID, protocol.ID)    {}
func (t *executionPayloadTracer) OnClosedOutboundStream(peer.ID)              {}
func (t *executionPayloadTracer) Join(string)                                 {}
func (t *executionPayloadTracer) Leave(string)                                {}
func (t *executionPayloadTracer) Graft(peer.ID, string)                       {}
func (t *executionPayloadTracer) Prune(peer.ID, string)                       {}
func (t *executionPayloadTracer) ValidateMessage(*libp2ppubsub.Message)       {}
func (t *executionPayloadTracer) RejectMessage(*libp2ppubsub.Message, string) {}
func (t *executionPayloadTracer) ThrottlePeer(peer.ID)                        {}
func (t *executionPayloadTracer) RecvRPC(*libp2ppubsub.RPC)                   {}
func (t *executionPayloadTracer) SendRPC(*libp2ppubsub.RPC, peer.ID)          {}
func (t *executionPayloadTracer) DropRPC(*libp2ppubsub.RPC, peer.ID)          {}
func (t *executionPayloadTracer) UndeliverableMessage(*libp2ppubsub.Message)  {}
