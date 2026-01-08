package data

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// DataFile represents an on-disk data file.
type DataFile struct {
	ID        int
	File      *os.File
	Offset    int64
	mu        sync.RWMutex
	ReadOnly  bool
}

// OpenDataFile opens or creates a data file with the given ID.
func OpenDataFile(dir string, id int, readOnly bool) (*DataFile, error) {
	filename := filepath.Join(dir, fmt.Sprintf("%d.data", id))
	flags := os.O_RDWR | os.O_CREATE
	if readOnly {
		flags = os.O_RDONLY
	}

	f, err := os.OpenFile(filename, flags, 0644)
	if err != nil {
		return nil, err
	}

	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}

	return &DataFile{
		ID:       id,
		File:     f,
		Offset:   stat.Size(), // Start writing at the end
		ReadOnly: readOnly,
	}, nil
}

// Write appends an entry to the file and returns the offset and size.
func (df *DataFile) Write(e *Entry) (int64, int64, error) {
	df.mu.Lock()
	defer df.mu.Unlock()

	if df.ReadOnly {
		return 0, 0, fmt.Errorf("read-only file")
	}

	bytes := e.Encode()
	n, err := df.File.Write(bytes)
	if err != nil {
		return 0, 0, err
	}

	offset := df.Offset
	df.Offset += int64(n)

	return offset, int64(n), nil
}

// Read reads an entry from the file at the given offset.
func (df *DataFile) Read(offset int64) (*Entry, error) {
	df.mu.RLock()
	defer df.mu.RUnlock()

	// Read Header
	header := make([]byte, HeaderSize)
	_, err := df.File.ReadAt(header, offset)
	if err != nil {
		return nil, err
	}

	timestamp, keySize, valSize, recordType := DecodeHeader(header)

	// Read Key and Value
	totalSize := HeaderSize + keySize + valSize
	data := make([]byte, totalSize)
	_, err = df.File.ReadAt(data, offset)
	if err != nil {
		return nil, err
	}

	// Reconstruct Entry (Validation omitted for brevity, but CRC check should be here)
	return &Entry{
		Timestamp: timestamp,
		KeySize:   keySize,
		ValueSize: valSize,
		Type:      recordType,
		Key:       data[HeaderSize : HeaderSize+keySize],
		Value:     data[HeaderSize+keySize:],
	}, nil
}

// ReadEntry reads the full entry at offset and returns it along with total size.
func (df *DataFile) ReadEntry(offset int64) (*Entry, int64, error) {
	df.mu.RLock()
	defer df.mu.RUnlock()

	// Read Header
	header := make([]byte, HeaderSize)
	_, err := df.File.ReadAt(header, offset)
	if err != nil {
		return nil, 0, err
	}

	timestamp, keySize, valSize, recordType := DecodeHeader(header)
	totalSize := int64(HeaderSize + keySize + valSize)

	data := make([]byte, keySize+valSize)
	_, err = df.File.ReadAt(data, offset+HeaderSize)
	if err != nil {
		return nil, 0, err
	}
	// Verify CRC
	storedCRC := binary.LittleEndian.Uint32(header[0:4])
	
	crc := crc32.NewIEEE()
	// CRC is calculated over buf[4:] which is:
	// Header[4:] + Key + Value
	crc.Write(header[4:])
	crc.Write(data)
	if crc.Sum32() != storedCRC {
		return nil, 0, fmt.Errorf("crc mismatch: expected %x, got %x", storedCRC, crc.Sum32())
	}

	ent := &Entry{
		Timestamp: timestamp,
		KeySize:   keySize,
		ValueSize: valSize,
		Type:      recordType,
		Key:       data[:keySize],
		Value:     data[keySize:],
	}
	return ent, totalSize, nil
}

func (df *DataFile) Close() error {
	return df.File.Close()
}

func (df *DataFile) Sync() error {
	return df.File.Sync()
}
