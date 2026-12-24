package consensus_test

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/golang/snappy"
	"github.com/stretchr/testify/require"

	"github.com/getoptimum/optimum-gateway/pkg/protocol/consensus"
)

// envelopeFixtureSlot3435697 is the exact gossip wire payload (snappy(SSZ)) for a
// SignedExecutionPayloadEnvelope with slot_number=3435697, builder_index=9,
// beacon_block_root=0xAB×32 and a non-empty extra_data, produced by Prysm v7.4.0's
// encoder.SszNetworkEncoder.EncodeGossip. The non-empty variable section guards against a
// regression that reads the slot from the wrong (variable-shifted) offset.
const envelopeFixtureSlot3435697 = "e805106400000022fe01007a01002450000000700200000900090100ab7a01000011fa010000334a0100fa5300041144fe0100fe0100fe0100fa01007e400129da6601000c1c0200007e44007e01000c2002000001043e0100011408b16c3405171cdeadbeef140000003e0400"

func TestDecodeExecutionPayloadEnvelopeMeta(t *testing.T) {
	raw, err := hex.DecodeString(envelopeFixtureSlot3435697)
	require.NoError(t, err)

	meta, err := consensus.DecodeExecutionPayloadEnvelopeMeta(raw)
	require.NoError(t, err)
	require.Equal(t, uint64(3435697), meta.Slot)
	require.Equal(t, bytes.Repeat([]byte{0xAB}, 32), meta.BeaconBlockRoot)
}

func TestDecodeExecutionPayloadEnvelopeMetaInvalid(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		_, err := consensus.DecodeExecutionPayloadEnvelopeMeta(nil)
		require.Error(t, err)
	})

	t.Run("invalid snappy", func(t *testing.T) {
		_, err := consensus.DecodeExecutionPayloadEnvelopeMeta([]byte{0xff, 0xff, 0xff})
		require.Error(t, err)
		require.Contains(t, err.Error(), "snappy")
	})

	t.Run("decompressed payload too short", func(t *testing.T) {
		raw := snappy.Encode(nil, make([]byte, 200))
		_, err := consensus.DecodeExecutionPayloadEnvelopeMeta(raw)
		require.Error(t, err)
		require.Contains(t, err.Error(), "too short")
	})

	t.Run("wrong message offset", func(t *testing.T) {
		b := make([]byte, 720)
		b[0] = 0x63 // 99, not 100
		raw := snappy.Encode(nil, b)
		_, err := consensus.DecodeExecutionPayloadEnvelopeMeta(raw)
		require.Error(t, err)
		require.Contains(t, err.Error(), "message offset")
	})
}
