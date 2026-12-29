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
	envMessageOffset   = 100                                         // SSZ offset to the ExecutionPayloadEnvelope message
	envPayloadInnerOff = 80                                          // offset to the payload, relative to the message start
	envSlotStart       = envMessageOffset + envPayloadInnerOff + 532 // 712
	envSlotEnd         = envSlotStart + 8                            // 720
)

// DecodeExecutionPayloadEnvelopeSlot reads the envelope slot and asserts the SSZ offset prefixes
// so a layout change fails loudly instead of returning a garbage slot.
func DecodeExecutionPayloadEnvelopeSlot(encoded []byte) (uint64, error) {
	sszBytes, err := utils.DecodeSnappy(encoded, utils.MaxGossipPayloadSize)
	if err != nil {
		return 0, fmt.Errorf("decode execution_payload gossip: snappy: %w", err)
	}
	if len(sszBytes) < envSlotEnd {
		return 0, fmt.Errorf("decode execution_payload gossip: payload too short (%d < %d)", len(sszBytes), envSlotEnd)
	}
	if off := binary.LittleEndian.Uint32(sszBytes[:gossipPrefixLen]); off != envMessageOffset {
		return 0, fmt.Errorf("decode execution_payload gossip: unexpected message offset %d", off)
	}
	if off := binary.LittleEndian.Uint32(sszBytes[envMessageOffset : envMessageOffset+gossipPrefixLen]); off != envPayloadInnerOff {
		return 0, fmt.Errorf("decode execution_payload gossip: unexpected payload offset %d", off)
	}
	return binary.LittleEndian.Uint64(sszBytes[envSlotStart:envSlotEnd]), nil
}
