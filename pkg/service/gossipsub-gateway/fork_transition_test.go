package gossipsub_gateway

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	libp2ppubsub "github.com/libp2p/go-libp2p-pubsub"
	pubsubpb "github.com/libp2p/go-libp2p-pubsub/pb"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/stretchr/testify/require"

	commonentities "github.com/getoptimum/optimum-common/pkg/entities"
	"github.com/getoptimum/optimum-common/pkg/pointers"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/forks"
	"github.com/getoptimum/optimum-gateway/pkg/protocol/topics"
	"github.com/getoptimum/optimum-gateway/pkg/service/aggregator"
	"github.com/getoptimum/optimum-gateway/pkg/service/telemetry/tracer"
	"github.com/getoptimum/optimum-gateway/pkg/test_utils"
	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

const (
	forkCurDigest  = "deadbeef" // bootstrap fork_digest in newGateway
	forkNextDigest = "ddeeff00" // bootstrap future_fork in newGateway
)

// startForkGatewayHost builds the gateway CL host with the same pubsub options as setupLibP2PHost.
func startForkGatewayHost(t *testing.T, svc *Service) {
	t.Helper()
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = h.Close() })
	svc.hostLibP2P = h
	svc.peerTopicTracer = tracer.NewPeerTopicTracer(svc.log, svc.GetForkDigestManager())
	svc.ps, err = libp2ppubsub.NewGossipSub(svc.ctx, h,
		libp2ppubsub.WithMessageSignaturePolicy(libp2ppubsub.StrictNoSign),
		libp2ppubsub.WithNoAuthor(),
		libp2ppubsub.WithSeenMessagesTTL(gossipSubSeenTTL),
		libp2ppubsub.WithMessageIdFn(svc.pubsubMsgID),
		libp2ppubsub.WithGossipSubParams(pubsubGossipParam()),
		libp2ppubsub.WithPeerExchange(false),
		libp2ppubsub.WithMaxMessageSize(consensus.MaxCompressedGossipSize()),
		libp2ppubsub.WithEventTracer(svc.peerTopicTracer),
	)
	require.NoError(t, err)
}

type forkCL struct {
	self peer.ID
	ps   *libp2ppubsub.PubSub
	mu   sync.Mutex
	recv map[string]int
}

func startForkCL(t *testing.T, svc *Service) *forkCL {
	t.Helper()
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = h.Close() })
	ps, err := libp2ppubsub.NewGossipSub(t.Context(), h,
		libp2ppubsub.WithMessageSignaturePolicy(libp2ppubsub.StrictNoSign),
		libp2ppubsub.WithNoAuthor(),
		libp2ppubsub.WithMessageIdFn(func(m *pubsubpb.Message) string {
			return consensus.MsgID(pointers.FromPointer(m.Topic), m.Data)
		}),
	)
	require.NoError(t, err)
	require.NoError(t, h.Connect(t.Context(), peer.AddrInfo{ID: svc.hostLibP2P.ID(), Addrs: svc.hostLibP2P.Addrs()}))
	return &forkCL{self: h.ID(), ps: ps, recv: map[string]int{}}
}

func (c *forkCL) subscribe(t *testing.T, topic string) *libp2ppubsub.Topic {
	t.Helper()
	tp, err := c.ps.Join(topic)
	require.NoError(t, err)
	sub, err := tp.Subscribe()
	require.NoError(t, err)
	go func() {
		for {
			msg, err := sub.Next(t.Context())
			if err != nil {
				return
			}
			if msg.GetFrom() == c.self || msg.ReceivedFrom == c.self {
				continue
			}
			c.mu.Lock()
			c.recv[topic]++
			c.mu.Unlock()
		}
	}()
	return tp
}

func (c *forkCL) count(topic string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.recv[topic]
}

func packedForkAttestation(t *testing.T, attester uint64) []byte {
	t.Helper()
	att := &consensus.SingleAttestation{
		CommitteeIndex: 1,
		AttesterIndex:  consensus.ValidatorIndex(attester),
		Data: consensus.AttestationData{
			Slot: 100, CommitteeIndex: 0, BeaconBlockRoot: test_utils.Arr32(1),
			Source: consensus.Checkpoint{Epoch: 2, Root: test_utils.Arr32(2)},
			Target: consensus.Checkpoint{Epoch: 3, Root: test_utils.Arr32(3)},
		},
		Signature: test_utils.Arr96(byte(attester)),
	}
	packer := aggregator.NewAttestationPacker(func(uint64) bool { return true })
	srcTopic := topics.BuildFullTopic(forkCurDigest, "beacon_attestation_5")
	require.NoError(t, packer.Add(topics.ParseTopicMeta(srcTopic), test_utils.SSZSnappyEncode(t, att)))
	out, err := packer.EncodeCurrent()
	require.NoError(t, err)
	require.Len(t, out, 1)
	return out[0]
}

func waitForkMesh(t *testing.T, svc *Service, cl *forkCL, topic string) {
	t.Helper()
	require.Eventually(t, func() bool { return len(svc.ps.ListPeers(topic)) == 1 }, 10*time.Second, 50*time.Millisecond)
	require.Eventually(t, func() bool { return len(cl.ps.ListPeers(topic)) == 1 }, 10*time.Second, 50*time.Millisecond)
	time.Sleep(2 * time.Second) // one heartbeat past graft, so the first publish is forwarded
}

func TestForkTransitionAggregatedAttestations(t *testing.T) {
	svc, _ := newGateway(t)
	fm := svc.GetForkDigestManager()
	require.True(t, fm.CheckForkSupported(forkCurDigest))
	require.True(t, fm.CheckForkSupported(forkNextDigest))

	startForkGatewayHost(t, svc)
	svc.subscribeOnce()
	go svc.handleMessagesFromMumP2PNode()
	cl := startForkCL(t, svc)

	oldTopic := topics.BuildFullTopic(forkCurDigest, "beacon_attestation_5")
	newTopic := topics.BuildFullTopic(forkNextDigest, "beacon_attestation_5")
	oldTp := cl.subscribe(t, oldTopic)
	waitForkMesh(t, svc, cl, oldTopic)

	deliver := func(attester uint64) {
		svc.mumP2PMessages <- &commonentities.P2PMessage{
			SourceNodeID: testPeerID,
			Topic:        mumP2PAggregatedMessagesTopic,
			Message:      packedForkAttestation(t, attester),
		}
	}
	waitCount := func(topic string, n int) {
		require.Eventually(t, func() bool { return cl.count(topic) == n }, 10*time.Second, 50*time.Millisecond)
	}

	deliver(1)
	waitCount(oldTopic, 1)
	require.Equal(t, 0, cl.count(newTopic))

	newTp := cl.subscribe(t, newTopic)
	require.Eventually(t, func() bool {
		return slices.Contains(svc.peerTopicTracer.GetDiscoveredTopics(), newTopic)
	}, 10*time.Second, 50*time.Millisecond)
	require.Equal(t, forkCurDigest, fm.ActiveDigest())

	svc.refreshTopics()
	waitForkMesh(t, svc, cl, newTopic)
	deliver(2)
	waitCount(oldTopic, 2)
	require.Equal(t, 0, cl.count(newTopic))
	require.Equal(t, forkCurDigest, fm.ActiveDigest())

	require.NoError(t, newTp.Publish(t.Context(), []byte{1}))
	require.Eventually(t, func() bool { return fm.ActiveDigest() == forkNextDigest }, 10*time.Second, 50*time.Millisecond)

	deliver(3)
	waitCount(newTopic, 1)
	require.Equal(t, 2, cl.count(oldTopic))

	require.NoError(t, oldTp.Publish(t.Context(), []byte{2}))
	require.Never(t, func() bool { return fm.ActiveDigest() != forkNextDigest }, time.Second, 50*time.Millisecond)

	deliver(4)
	waitCount(newTopic, 2)
	require.Equal(t, 2, cl.count(oldTopic))
}

func TestRefreshTopicsFollowsBootstrapForkDigests(t *testing.T) {
	prevSync := forks.SyncInterval
	forks.SyncInterval = 100 * time.Millisecond
	t.Cleanup(func() { forks.SyncInterval = prevSync })

	svc, bootstrap := newGateway(t)
	fm := svc.GetForkDigestManager()
	startForkGatewayHost(t, svc)
	svc.nodeMumP2P = test_utils.NewTestNode(t.Context(), t, svc.log, "fork-topics", t.TempDir())

	const unknownDigest = "abcdef12"
	allTopics := len(svc.filterAndBuildEthTopics(forkCurDigest, false))
	block := func(digest string) string { return topics.BuildFullTopic(digest, utils.BeaconBlockBase) }
	payload := func(digest string) string { return topics.BuildFullTopic(digest, utils.ExecutionPayloadBase) }
	joined := func(digest string) int {
		n := 0
		for _, topic := range svc.libP2PTopics.Keys() {
			if topics.GetForkDigestFromTopic(topic) == digest {
				n++
			}
		}
		return n
	}
	onMum := func(topic string) bool { return slices.Contains(svc.nodeMumP2P.GetTopics(), topic) }
	setFork := func(current, dropped string) {
		bootstrap.SetForkResponse(map[string]any{"chain_id": "hoodi", "fork_digest": current, "future_fork": ""})
		require.Eventually(t, func() bool {
			return fm.CheckForkSupported(current) && !fm.CheckForkSupported(dropped)
		}, 10*time.Second, 50*time.Millisecond)
		require.Equal(t, current, fm.ActiveDigest())
	}
	refresh := func() {
		done := make(chan struct{})
		go func() {
			svc.refreshTopics()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("refreshTopics blocked")
		}
	}

	// startup joins every topic of the active digest
	svc.subscribeOnce()
	require.Equal(t, allTopics, joined(forkCurDigest))
	require.Zero(t, joined(forkNextDigest))
	require.True(t, onMum(block(forkCurDigest)))
	require.True(t, onMum(payload(forkCurDigest)))

	// overlap: the CL advertises next-fork topics and one unsupported digest
	cl := startForkCL(t, svc)
	advertised := []string{
		block(forkCurDigest),
		block(forkNextDigest),
		topics.BuildFullTopic(forkNextDigest, "beacon_attestation_5"),
		block(unknownDigest),
	}
	for _, topic := range advertised {
		cl.subscribe(t, topic)
	}
	require.Eventually(t, func() bool {
		discovered := svc.peerTopicTracer.GetDiscoveredTopics()
		return !slices.ContainsFunc(advertised, func(topic string) bool { return !slices.Contains(discovered, topic) })
	}, 10*time.Second, 50*time.Millisecond)
	refresh()
	require.Equal(t, allTopics, joined(forkCurDigest))
	require.Equal(t, 2, joined(forkNextDigest))
	require.Zero(t, joined(unknownDigest))
	require.True(t, onMum(block(forkCurDigest)))
	require.True(t, onMum(payload(forkCurDigest)))
	require.True(t, onMum(block(forkNextDigest)))
	require.False(t, onMum(payload(forkNextDigest)))
	require.False(t, onMum(block(unknownDigest)))
	waitForkMesh(t, svc, cl, block(forkCurDigest))

	// bootstrap drops the old digest: leave its topics, keep the new fork
	setFork(forkNextDigest, forkCurDigest)
	refresh()
	require.Zero(t, joined(forkCurDigest))
	require.False(t, onMum(block(forkCurDigest)))
	require.False(t, onMum(payload(forkCurDigest)))
	require.Equal(t, allTopics, joined(forkNextDigest))
	require.True(t, onMum(block(forkNextDigest)))
	require.True(t, onMum(payload(forkNextDigest)))
	require.Zero(t, joined(unknownDigest))
	require.Eventually(t, func() bool { return len(cl.ps.ListPeers(block(forkCurDigest))) == 0 }, 10*time.Second, 50*time.Millisecond)

	// the CL is still subscribed to the old topic, so a later refresh must not rejoin it
	refresh()
	require.Zero(t, joined(forkCurDigest))
	require.False(t, onMum(block(forkCurDigest)))
	require.False(t, onMum(payload(forkCurDigest)))

	// bootstrap flaps back and forth: every topic of the active digest comes back each time
	setFork(forkCurDigest, forkNextDigest)
	refresh()
	require.Equal(t, allTopics, joined(forkCurDigest))
	require.True(t, onMum(block(forkCurDigest)))
	require.True(t, onMum(payload(forkCurDigest)))
	require.Zero(t, joined(forkNextDigest))
	require.False(t, onMum(block(forkNextDigest)))
	require.False(t, onMum(payload(forkNextDigest)))

	setFork(forkNextDigest, forkCurDigest)
	refresh()
	require.Equal(t, allTopics, joined(forkNextDigest))
	require.True(t, onMum(block(forkNextDigest)))
	require.True(t, onMum(payload(forkNextDigest)))
	require.Zero(t, joined(forkCurDigest))
	require.False(t, onMum(block(forkCurDigest)))
	require.False(t, onMum(payload(forkCurDigest)))
	require.Zero(t, joined(unknownDigest))
}

// Stream-only has no CL tracer. Refresh joins the active beacon block and
// execution payload on mump2p, never the libp2p host, and leaves the previous
// digest's topics in place.
func TestRefreshTopicsStreamOnlyNilTracer(t *testing.T) {
	prevSync := forks.SyncInterval
	forks.SyncInterval = 100 * time.Millisecond
	t.Cleanup(func() { forks.SyncInterval = prevSync })

	svc, bootstrap := newGateway(t)
	startForkGatewayHost(t, svc) // real pubsub, so a libp2p subscribe would show up in libP2PTopics
	svc.peerTopicTracer = nil
	svc.cfg.StreamOnly = true
	fm := svc.GetForkDigestManager()
	block := func(digest string) string { return topics.BuildFullTopic(digest, utils.BeaconBlockBase) }
	payload := func(digest string) string { return topics.BuildFullTopic(digest, utils.ExecutionPayloadBase) }
	refresh := func() {
		t.Helper()
		done := make(chan struct{})
		go func() {
			svc.refreshTopics()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("refreshTopics blocked")
		}
	}

	refresh() // no mump2p node yet
	require.Empty(t, svc.libP2PTopics.Keys())

	svc.nodeMumP2P = test_utils.NewTestNode(t.Context(), t, svc.log, "stream-only", t.TempDir())
	refresh()
	require.ElementsMatch(t, []string{block(forkCurDigest), payload(forkCurDigest)}, svc.nodeMumP2P.GetTopics())
	require.Empty(t, svc.libP2PTopics.Keys())

	refresh() // already joined: still the same topics
	require.ElementsMatch(t, []string{block(forkCurDigest), payload(forkCurDigest)}, svc.nodeMumP2P.GetTopics())

	bootstrap.SetForkResponse(map[string]any{"chain_id": "hoodi", "fork_digest": forkNextDigest, "future_fork": ""})
	require.Eventually(t, func() bool {
		return fm.ActiveDigest() == forkNextDigest && !fm.CheckForkSupported(forkCurDigest)
	}, 10*time.Second, 50*time.Millisecond)
	refresh()
	require.ElementsMatch(t, []string{block(forkCurDigest), payload(forkCurDigest), block(forkNextDigest), payload(forkNextDigest)}, svc.nodeMumP2P.GetTopics())
	require.Empty(t, svc.libP2PTopics.Keys())
}
