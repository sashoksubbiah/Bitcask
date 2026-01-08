package data

import (
	"encoding/binary"
)

// HintHeaderSize is the size of the hint header:
// Timestamp (8) + KeySize (4) + ValueSize (4) + ValuePos (8) = 24 bytes
const HintHeaderSize = 24

// Hint represents an entry in the hint file.
type Hint struct {
	Timestamp uint64
	KeySize   uint32
	ValueSize uint32
	ValuePos  uint64
	Key       []byte
}

// EncodeHint serializes the Hint into a byte slice.
func (h *Hint) Encode() []byte {
	totalSize := HintHeaderSize + h.KeySize
	buf := make([]byte, totalSize)

	binary.LittleEndian.PutUint64(buf[0:8], h.Timestamp)
	binary.LittleEndian.PutUint32(buf[8:12], h.KeySize)
	binary.LittleEndian.PutUint32(buf[12:16], h.ValueSize)
	binary.LittleEndian.PutUint64(buf[16:24], h.ValuePos)

	copy(buf[HintHeaderSize:], h.Key)
	return buf
}

// DecodeHintHeader extracts metadata from the fixed-size hint header.
func DecodeHintHeader(buf []byte) (timestamp uint64, keySize, valueSize uint32, valuePos uint64) {
	timestamp = binary.LittleEndian.Uint64(buf[0:8])
	keySize = binary.LittleEndian.Uint32(buf[8:12])
	valueSize = binary.LittleEndian.Uint32(buf[12:16])
	valuePos = binary.LittleEndian.Uint64(buf[16:24])
	return
}
