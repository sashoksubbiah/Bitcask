package data

import (
	"encoding/binary"
	"hash/crc32"
	"time"
)

// HeaderSize is the size of the header in bytes:
// CRC (4) + Timestamp (8) + KeySize (4) + ValueSize (4) + Type (1) = 21 bytes
const HeaderSize = 21

const (
	TypeNormal    uint8 = 0
	TypeTombstone uint8 = 1
)

// Entry represents a record in the Bitcask data file.
type Entry struct {
	CRC       uint32
	Timestamp uint64 // Nanoseconds
	KeySize   uint32
	ValueSize uint32
	Type      uint8 // 0 = Normal, 1 = Tombstone
	Key       []byte
	Value     []byte
}

// NewEntry creates a new Entry with the current timestamp.
func NewEntry(key, value []byte) *Entry {
	return &Entry{
		Timestamp: uint64(time.Now().UnixNano()),
		KeySize:   uint32(len(key)),
		ValueSize: uint32(len(value)),
		Type:      TypeNormal,
		Key:       key,
		Value:     value,
	}
}

// NewTombstone creates a delete marker.
func NewTombstone(key []byte) *Entry {
	return &Entry{
		Timestamp: uint64(time.Now().UnixNano()),
		KeySize:   uint32(len(key)),
		ValueSize: 0,
		Type:      TypeTombstone,
		Key:       key,
		Value:     nil,
	}
}

// Encode serializes the Entry into a byte slice.
func (e *Entry) Encode() []byte {
	totalSize := HeaderSize + e.KeySize + e.ValueSize
	buf := make([]byte, totalSize)

	// Write Header (skipping CRC for now)
	binary.LittleEndian.PutUint64(buf[4:12], e.Timestamp)
	binary.LittleEndian.PutUint32(buf[12:16], e.KeySize)
	binary.LittleEndian.PutUint32(buf[16:20], e.ValueSize)
	buf[20] = e.Type

	// Write Key and Value
	copy(buf[HeaderSize:], e.Key)
	copy(buf[HeaderSize+e.KeySize:], e.Value)

	// Calculate and write CRC
	// CRC covers Timestamp, KeySize, ValSize, Type, Key, Value
	crc := crc32.ChecksumIEEE(buf[4:])
	binary.LittleEndian.PutUint32(buf[0:4], crc)
	e.CRC = crc

	return buf
}

// DecodeHeader extracts metadata from the fixed-size header.
func DecodeHeader(buf []byte) (timestamp uint64, keySize, valueSize uint32, recordType uint8) {
	timestamp = binary.LittleEndian.Uint64(buf[4:12])
	keySize = binary.LittleEndian.Uint32(buf[12:16])
	valueSize = binary.LittleEndian.Uint32(buf[16:20])
	recordType = buf[20]
	return
}
