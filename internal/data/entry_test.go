package data

import (
	"bytes"
	"testing"
)

func TestEntryEncodeDecode(t *testing.T) {
	key := []byte("test-key")
	value := []byte("test-value")
	
	entry := NewEntry(key, value)
	encoded := entry.Encode()

	// Decode Header
	ts, kSize, vSize, typ := DecodeHeader(encoded)

	if kSize != uint32(len(key)) {
		t.Errorf("Expected key size %d, got %d", len(key), kSize)
	}
	if vSize != uint32(len(value)) {
		t.Errorf("Expected value size %d, got %d", len(value), vSize)
	}
	if typ != TypeNormal {
		t.Errorf("Expected type Normal, got %d", typ)
	}
	if ts == 0 {
		t.Error("Timestamp should not be 0")
	}

	// Verify content matches (manual offset check)
	// Header is 21 bytes
	if !bytes.Equal(encoded[HeaderSize:HeaderSize+len(key)], key) {
		t.Error("Key mismatch in encoded bytes")
	}
}

func TestTombstone(t *testing.T) {
	key := []byte("deleted-key")
	entry := NewTombstone(key)
	encoded := entry.Encode()

	_, _, vSize, typ := DecodeHeader(encoded)
	
	if typ != TypeTombstone {
		t.Errorf("Expected type Tombstone, got %d", typ)
	}
	if vSize != 0 {
		t.Errorf("Expected value size 0 for tombstone, got %d", vSize)
	}
}
