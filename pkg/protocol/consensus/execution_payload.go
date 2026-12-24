package consensus

import (
	"encoding/binary"
	"fmt"

	"github.com/getoptimum/optimum-gateway/pkg/utils"
)

// slot_number is the last field of the envelope fixed section, so variable-length payload
// data sits after it and these offsets are invariant. Verified against Prysm's EncodeGossip;
// the SSZ layout is in the PR body.
const (
	envMessageOffset   = 100 // SSZ offset to the ExecutionPayloadEnvelope message
	envPayloadInnerOff = 80  // offset to the payload, relative to the message start
	envBeaconRootStart = 116 // beacon_block_root[32]
	envBeaconRootEnd   = 148
	envSlotStart       = envMessageOffset + envPayloadInnerOff + 532 // 712
	envSlotEnd         = envSlotStart + 8                            // 720
)

// ExecutionPayloadEnvelopeMeta is the slot and beacon block root; the payload body is not parsed.
type ExecutionPayloadEnvelopeMeta struct {
	Slot            uint64
	BeaconBlockRoot []byte
}

// DecodeExecutionPayloadEnvelopeMeta asserts the SSZ offset prefixes so a layout change fails
// loudly instead of returning a garbage slot.
func DecodeExecutionPayloadEnvelopeMeta(encoded []byte) (*ExecutionPayloadEnvelopeMeta, error) {
	sszBytes, err := utils.DecodeSnappy(encoded, utils.MaxGossipPayloadSize)
	if err != nil {
		return nil, fmt.Errorf("decode execution_payload gossip: snappy: %w", err)
	}
	if len(sszBytes) < envSlotEnd {
		return nil, fmt.Errorf("decode execution_payload gossip: payload too short (%d < %d)", len(sszBytes), envSlotEnd)
	}
	if off := binary.LittleEndian.Uint32(sszBytes[:gossipPrefixLen]); off != envMessageOffset {
		return nil, fmt.Errorf("decode execution_payload gossip: unexpected message offset %d", off)
	}
	if off := binary.LittleEndian.Uint32(sszBytes[envMessageOffset : envMessageOffset+gossipPrefixLen]); off != envPayloadInnerOff {
		return nil, fmt.Errorf("decode execution_payload gossip: unexpected payload offset %d", off)
	}
	root := make([]byte, 32)
	copy(root, sszBytes[envBeaconRootStart:envBeaconRootEnd])
	return &ExecutionPayloadEnvelopeMeta{
		Slot:            binary.LittleEndian.Uint64(sszBytes[envSlotStart:envSlotEnd]),
		BeaconBlockRoot: root,
	}, nil
}
