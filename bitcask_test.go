package bitcask

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestBitcask_PutGet(t *testing.T) {
	dir, _ := os.MkdirTemp("", "bitcask-test")
	defer os.RemoveAll(dir)

	db, err := Open(dir)
	if err != nil {
		t.Fatalf("Failed to open db: %v", err)
	}
	defer db.Close()

	key := []byte("name")
	val := []byte("bitcask-go")

	if err := db.Put(key, val); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	got, err := db.Get(key)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if string(got) != string(val) {
		t.Errorf("Expected %s, got %s", val, got)
	}
}

func TestBitcask_Delete(t *testing.T) {
	dir, _ := os.MkdirTemp("", "bitcask-test-delete")
	defer os.RemoveAll(dir)

	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	key := []byte("foo")
	db.Put(key, []byte("bar"))

	if err := db.Delete(key); err != nil {
		t.Fatal(err)
	}

	_, err = db.Get(key)
	if err != ErrKeyNotFound {
		t.Errorf("Expected ErrKeyNotFound, got %v", err)
	}
}

func TestBitcask_Merge(t *testing.T) {
	dir, _ := os.MkdirTemp("", "bitcask-test-merge")
	defer os.RemoveAll(dir)

	// Set small max file size to force rotation (e.g., 60 bytes)
	// Entry overhead is ~21 + key + value.
	// "key1" (4) + "value1" (6) = 10 bytes payload. Total ~31 bytes.
	// So 2 entries ~ 62 bytes.
	db, err := Open(dir, WithMaxFileSize(50)) 
	if err != nil {
		t.Fatal(err)
	}
	
	// Write 2 keys. First should trigger rotation or be in first file?
	// File 0: key1 (offset 0 -> 31)
	db.Put([]byte("key1"), []byte("value1")) 
	// File 0 size now 31. max 50.
	
	// File 0: key2 (writes to offset 31 -> 62). Exceeds 50.
	// After write, it rotates.
	db.Put([]byte("key2"), []byte("value2"))
	
	// Now Active File is File 1.
	// File 0 is older.
	
	// Let's overwrite key1 to make the old version garbage
	db.Put([]byte("key1"), []byte("new-value1"))
	
	// Now File 0 contains:
	// - key1 (old)
	// - key2 (valid)
	// Active File (1) contains:
	// - key1 (new)
	
	// Run Merge
	if err := db.Merge(); err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	
	// Verify
	// Both keys should still be retrievable
	val, _ := db.Get([]byte("key1"))
	if string(val) != "new-value1" {
		t.Errorf("Expected new-value1, got %s", val)
	}
	val, _ = db.Get([]byte("key2"))
	if string(val) != "value2" {
		t.Errorf("Expected value2, got %s", val)
	}
	
	db.Close()
	
	// Verify Files
	// Should have File 1 (Active) and File 0 (Merged).
	// But Wait! My Merge logic renamed the merge file to "0.data".
	// And active file was "1.data".
	// The content of old 0.data had 2 entries. One garbage.
	// New 0.data should have 1 entry (key2).
	
	// Let's check keys in a fresh open
	db2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	
	keys := db2.ListKeys()
	if len(keys) != 2 {
		t.Errorf("Expected 2 keys, got %d", len(keys))
	}
}

func TestBitcask_HintRecovery(t *testing.T) {
	dir, _ := os.MkdirTemp("", "bitcask-test-hint")
	defer os.RemoveAll(dir)
	
	db, err := Open(dir, WithMaxFileSize(50))
	if err != nil {
		t.Fatal(err)
	}
	
	db.Put([]byte("key1"), []byte("value1"))
	db.Put([]byte("key2"), []byte("value2")) // Rotates
	
	if err := db.Merge(); err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	db.Close()
	
	// Check if .hint file exists
	if _, err := os.Stat(filepath.Join(dir, "0.hint")); os.IsNotExist(err) {
		t.Error("Hint file 0.hint not created after merge")
	}
	
	// Re-open (should use hint)
	db2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	
	val, err := db2.Get([]byte("key1"))
	if err != nil {
		t.Errorf("Get key1 failed: %v", err)
	}
	if string(val) != "value1" {
		t.Errorf("Expected value1, got %s", val)
	}
}

func TestBitcask_Recovery(t *testing.T) {
	dir, _ := os.MkdirTemp("", "bitcask-test-recovery")
	defer os.RemoveAll(dir)

	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	
	db.Put([]byte("k1"), []byte("v1"))
	db.Put([]byte("k2"), []byte("v2"))
	db.Delete([]byte("k1"))
	
	db.Close()

	// Re-open
	db2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	// k1 should be deleted
	if _, err := db2.Get([]byte("k1")); err != ErrKeyNotFound {
		t.Errorf("k1 should be deleted, got %v", err)
	}

	// k2 should exist
	val, err := db2.Get([]byte("k2"))
	if err != nil {
		t.Errorf("k2 missing: %v", err)
	}
	if string(val) != "v2" {
		t.Errorf("Expected v2, got %s", val)
	}
	
	// Check list keys
	keys := db2.ListKeys()
	if len(keys) != 1 {
		t.Errorf("Expected 1 key, got %d", len(keys))
	}
	if keys[0] != "k2" {
		t.Errorf("Expected key k2, got %s", keys[0])
	}
}

func BenchmarkBitcask_Put(b *testing.B) {
	dir, _ := os.MkdirTemp("", "bitcask-bench-put")
	defer os.RemoveAll(dir)
	db, _ := Open(dir)
	defer db.Close()

	key := []byte("key")
	val := []byte("value")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		db.Put(key, val)
	}
}

func BenchmarkBitcask_Get(b *testing.B) {
	dir, _ := os.MkdirTemp("", "bitcask-bench-get")
	defer os.RemoveAll(dir)
	db, _ := Open(dir)
	defer db.Close()

	key := []byte("key")
	val := []byte("value")
	db.Put(key, val)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		db.Get(key)
	}
}

func BenchmarkBitcask_ConcurrentPut(b *testing.B) {
	dir, _ := os.MkdirTemp("", "bitcask-bench-conc")
	defer os.RemoveAll(dir)
	db, _ := Open(dir)
	defer db.Close()

	key := []byte("key")
	val := []byte("value")

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			db.Put(key, val)
		}
	})
}

// BenchmarkBitcask_GetRandom tests random read performance which is more realistic.
func BenchmarkBitcask_GetRandom(b *testing.B) {
	dir, _ := os.MkdirTemp("", "bitcask-bench-rnd")
	defer os.RemoveAll(dir)
	db, _ := Open(dir)
	defer db.Close()

	// Pre-populate with 1000 keys
	keys := make([][]byte, 1000)
	for i := 0; i < 1000; i++ {
		k := []byte(fmt.Sprintf("key-%d", i))
		keys[i] = k
		db.Put(k, []byte("value"))
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			// Cyclic access for "randomness" without rand overhead
			db.Get(keys[i%1000])
			i++
		}
	})
}
