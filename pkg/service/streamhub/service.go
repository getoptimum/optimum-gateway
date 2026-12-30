package streamhub

import (
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/getoptimum/optimum-common/pkg/syncx"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry"
)

// DefaultBufferSize is the per-subscriber buffer depth used when Subscribe is
// given a non-positive size.
const DefaultBufferSize = 64

// Service broadcasts each BlockEvent to all subscribers; envelopes only reach
// subscribers that asked for them, so they never take a block-only buffer slot.
type Service struct {
	blocks  *syncx.Broadcaster[*BlockEvent]      // block-only subscribers
	all     *syncx.Broadcaster[*BlockEvent]      // subscribers that also want envelopes
	dropped *syncx.RWMap[string, *atomic.Uint64] // listener key -> subscriber drop counter
}

func New() *Service {
	return &Service{
		blocks:  syncx.NewBroadcaster[*BlockEvent](),
		all:     syncx.NewBroadcaster[*BlockEvent](),
		dropped: syncx.NewRWMap[string, *atomic.Uint64](),
	}
}

// Subscribe registers a block-only consumer with a bounded buffer of bufSize
// events. The caller drains Events() and must Close() when done.
func (s *Service) Subscribe(bufSize int) *Subscription { return s.subscribe(s.blocks, bufSize) }

// SubscribeWithEnvelopes is Subscribe for a consumer that also gets envelope events.
func (s *Service) SubscribeWithEnvelopes(bufSize int) *Subscription {
	return s.subscribe(s.all, bufSize)
}

func (s *Service) subscribe(bc *syncx.Broadcaster[*BlockEvent], bufSize int) *Subscription {
	if bufSize <= 0 {
		bufSize = DefaultBufferSize
	}
	key := uuid.New().String()
	ch := bc.RegisterBufferedListener(key, bufSize)
	sub := &Subscription{svc: s, bc: bc, key: key, events: ch}
	s.dropped.Store(key, &sub.dropped)
	return sub
}

// SubscriberCount is the number of active subscribers; it drops to zero once
// every Subscription is Closed.
func (s *Service) SubscriberCount() int { return s.dropped.Len() }

// Emit broadcasts ev without blocking; on a full subscriber buffer the event is
// dropped. ev is shared read-only, so callers must not mutate it afterwards.
func (s *Service) Emit(ev *BlockEvent) {
	onDrop := func(key string, num uint64) {
		if d, ok := s.dropped.Load(key); ok {
			d.Add(num)
		}
		for range num {
			telemetry.RecordStreamEventDropped()
		}
	}
	if ev.Kind != KindEnvelope {
		s.blocks.BroadcastTry(ev, onDrop)
	}
	s.all.BroadcastTry(ev, onDrop)
}

// Subscription is one consumer's bounded view of the stream.
type Subscription struct {
	svc     *Service
	bc      *syncx.Broadcaster[*BlockEvent]
	key     string
	events  chan *BlockEvent
	dropped atomic.Uint64
}

// Events is the read side of the buffer; Close() closes it.
func (s *Subscription) Events() <-chan *BlockEvent { return s.events }

// Dropped is the cumulative count of events dropped on overflow.
func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }

// Close unregisters the subscriber and closes its channel.
func (s *Subscription) Close() {
	s.bc.UnregisterListener(s.key)
	s.svc.dropped.Delete(s.key)
}
