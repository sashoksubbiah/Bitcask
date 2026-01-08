package bitcask

import (
	"bitcask/internal/data"
	"bitcask/internal/index"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrKeyNotFound = errors.New("key not found")
)

const (
	DefaultMaxFileSize = 10 * 1024 * 1024 // 10MB
)

type Bitcask struct {
	mu          sync.RWMutex
	dir         string
	activeFile  *data.DataFile
	olderFiles  map[int]*data.DataFile
	keyDir      *index.KeyDir
	maxFileSize int64
}

type Option func(*Bitcask)

func WithMaxFileSize(size int64) Option {
	return func(b *Bitcask) {
		b.maxFileSize = size
	}
}

// Open opens or creates a Bitcask database in the given directory.
func Open(dir string, opts ...Option) (*Bitcask, error) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, err
		}
	}

	b := &Bitcask{
		dir:         dir,
		olderFiles:  make(map[int]*data.DataFile),
		keyDir:      index.NewKeyDir(),
		maxFileSize: DefaultMaxFileSize,
	}
	
	for _, opt := range opts {
		opt(b)
	}

	// Load existing data
	if err := b.load(); err != nil {
		return nil, err
	}

	return b, nil
}

func (b *Bitcask) load() error {
	matches, err := filepath.Glob(filepath.Join(b.dir, "*.data"))
	if err != nil {
		return err
	}

	var fileIDs []int
	for _, match := range matches {
		base := filepath.Base(match)
		ext := filepath.Ext(base)
		idStr := strings.TrimSuffix(base, ext)
		id, err := strconv.Atoi(idStr)
		if err == nil {
			fileIDs = append(fileIDs, id)
		}
	}
	sort.Ints(fileIDs)

	for _, id := range fileIDs {
		// Open file
		// Note: We open all as read-only initially, but the last one will be active.
		// Actually, for simplicity, open all as RDWR so we can promote the last one.
		// Optimization: Open older ones as ReadOnly.
		isLast := id == fileIDs[len(fileIDs)-1]
		
		// For loading, we open all as ReadOnly for safety, then upgrade the last one or create new.
		// Wait, we need to populate KeyDir.
		df, err := data.OpenDataFile(b.dir, id, true) 
		if err != nil {
			return err
		}
		
		// Check for Hint File
		hintFilename := filepath.Join(b.dir, fmt.Sprintf("%d.hint", id))
		if _, err := os.Stat(hintFilename); err == nil {
			// Hint file exists!
			if err := b.loadHintFile(hintFilename, id); err != nil {
				// Fallback to data file if hint corrupted? 
				// For now, fail or fallback. Let's fallback.
				// fmt.Printf("Hint file error: %v, scanning data file...\n", err)
				if err := b.scanFile(df); err != nil {
					df.Close()
					return err
				}
			}
		} else {
			if err := b.scanFile(df); err != nil {
				df.Close()
				return err
			}
		}
		
		b.olderFiles[id] = df
	}

	// Handle Active File
	if len(fileIDs) > 0 {
		activeID := fileIDs[len(fileIDs)-1]
		// Re-open as active (read-write)
		olderReader := b.olderFiles[activeID]
		olderReader.Close()
		delete(b.olderFiles, activeID)
		
		activeFile, err := data.OpenDataFile(b.dir, activeID, false)
		if err != nil {
			return err
		}
		b.activeFile = activeFile
	} else {
		// New database
		activeFile, err := data.OpenDataFile(b.dir, 0, false)
		if err != nil {
			return err
		}
		b.activeFile = activeFile
	}

	return nil
}

// loadHintFile reads entries from a hint file and updates the KeyDir.
func (b *Bitcask) loadHintFile(filename string, fileID int) error {
	f, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer f.Close()

	var offset int64 = 0
	for {
		header := make([]byte, data.HintHeaderSize)
		_, err := f.ReadAt(header, offset)
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		timestamp, keySize, valSize, valPos := data.DecodeHintHeader(header)
		
		key := make([]byte, keySize)
		_, err = f.ReadAt(key, offset+data.HintHeaderSize)
		if err != nil {
			return err
		}

		// Update KeyDir
		b.keyDir.Put(string(key), &index.Item{
			FileID:    fileID,
			ValueSize: int64(valSize),
			ValuePos:  int64(valPos),
			Timestamp: timestamp,
		})

		offset += int64(data.HintHeaderSize + keySize)
	}
	return nil
}

// scanFile reads all entries in a file and updates struct KeyDir.
func (b *Bitcask) scanFile(df *data.DataFile) error {
	var offset int64 = 0
	for {
		// We need to peek at the header to get sizes without decoding everything first?
		// Or just try to read. DataFile.Read takes an offset.
		// Efficient scanning usually involves reading sequentially. 
		// Our DataFile struct is random-access primarily. 
		// Let's iterate using the filesize.
		
		// Optimization: Read header only, then skip body.
		// Ideally we add a Scan method to DataFile, but I'll do it manually here relying on ReadAt.
		// Note: accessing file info to check EOF.
		
		stat, err := df.File.Stat()
		if err != nil {
			return err
		}
		if offset >= stat.Size() {
			break
		}

		// Read Header
		header := make([]byte, data.HeaderSize)
		_, err = df.File.ReadAt(header, offset)
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		timestamp, keySize, valSize, recordType := data.DecodeHeader(header)
		totalSize := int64(data.HeaderSize + keySize + valSize)

		// Read Key (we need the key to update index)
		key := make([]byte, keySize)
		_, err = df.File.ReadAt(key, offset+data.HeaderSize)
		if err != nil {
			return err
		}

		if recordType == data.TypeTombstone {
			b.keyDir.Delete(string(key))
		} else {
			// Update KeyDir
			b.keyDir.Put(string(key), &index.Item{
				FileID:    df.ID,
				ValueSize: int64(valSize),
				ValuePos:  offset + int64(data.HeaderSize+keySize),
				Timestamp: timestamp,
			})
		}

		offset += totalSize
	}
	return nil
}

// Put stores a key and value in the database.
func (b *Bitcask) Put(key, value []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	entry := data.NewEntry(key, value)
	offset, n, err := b.activeFile.Write(entry)
	if err != nil {
		return err
	}

	b.keyDir.Put(string(key), &index.Item{
		FileID:    b.activeFile.ID,
		ValueSize: int64(len(value)),
		ValuePos:  offset + int64(data.HeaderSize+len(key)),
		Timestamp: entry.Timestamp,
	})

	// Check for rotation
	if b.activeFile.Offset >= b.maxFileSize {
		if err := b.rotateActiveFile(); err != nil {
			return err
		}
	}

	return nil
}

// Delete removes a key from the database.
func (b *Bitcask) Delete(key []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	entry := data.NewTombstone(key)
	_, _, err := b.activeFile.Write(entry)
	if err != nil {
		return err
	}

	b.keyDir.Delete(string(key))
	return nil
}

// ListKeys returns all keys in the database.
func (b *Bitcask) ListKeys() []string {
	return b.keyDir.List()
}

// rotateActiveFile closes the current active file and opens a new one.
// Callers must hold the lock.
func (b *Bitcask) rotateActiveFile() error {
	// Sync and close current active
	if err := b.activeFile.Sync(); err != nil {
		return err
	}
	
	// Re-open as ReadOnly for concurrent reads
	oldID := b.activeFile.ID
	if err := b.activeFile.Close(); err != nil {
		return err
	}
	
	oldFile, err := data.OpenDataFile(b.dir, oldID, true)
	if err != nil {
		return err
	}
	b.olderFiles[oldID] = oldFile

	// Open new active file
	newID := oldID + 1
	newActive, err := data.OpenDataFile(b.dir, newID, false)
	if err != nil {
		return err
	}
	b.activeFile = newActive

	return nil
}

// Merge compacts the database by merging older files into a new file.
func (b *Bitcask) Merge() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.olderFiles) == 0 {
		return nil
	}

	// Create a new merge file (temporary ID for now, or just next ID?)
	// To avoid conflict with active file, we should probably handle IDs carefully.
	// Simple strategy: Just use standard rotation to ensure we have a fresh active file, 
	// then compact EVERYTHING older than active.
	// But where do we put the result?
	// Bitcask paper says: "Merge process reads all non-active files... and produces a set of data files"
	// For simplicity, we will merge all older files into NEW older files (or just one big one?).
	// Let's create a temporary directory/file mechanism or just a new distinct ID range?
	// Easiest for this simplified implementation: 
	// 1. Create a "merge" file separate from ID sequence? No, file ID is needed for KeyDir.
	// 2. We can't reuse existing IDs easily.
	// Standard trick: Use a dedicated "merge" directory or separate naming, then rename.
	// But our `data.OpenDataFile` expects specific integer IDs.
	
	// Let's implement a simpler "Compact to new ID" strategy:
	// 1. Rotate active file (so everything current is now "older").
	// 2. Create a NEW Active File.
	// 3. Compact all older files into the NEW Active File? No, that mixes new writes.
	
	// Better strategy for this task:
	// 1. Merge all `olderFiles` into a single temporary file.
	// 2. Once done, close all `olderFiles`.
	// 3. Delete all `olderFiles`.
	// 4. Rename temp file to a new ID (e.g., base ID 0 or something valid).
	// But if we have active file ID 100, and we merge 0-99 into one file... what ID does it get?
	// It could be ID 0. But we just deleted 0.
	
	// Let's just create a new DB directory and swap? Too complex.
	
	// Let's use a "Compaction" file and a "Hint" file.
	mergeFilename := filepath.Join(b.dir, "merge.data.tmp")
	mergeFile, err := os.OpenFile(mergeFilename, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer os.Remove(mergeFilename)

	hintFilename := filepath.Join(b.dir, "merge.hint.tmp")
	hintFile, err := os.OpenFile(hintFilename, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		mergeFile.Close()
		return err
	}
	defer os.Remove(hintFilename)

	mergeDF := &data.DataFile{File: mergeFile, ID: -1}

	// Track new positions for KeyDir updates
	newPos := make(map[string]*index.Item)
	var offset int64 = 0

	// Iterate through all older files
	for _, oldDF := range b.olderFiles {
		if err := b.mergeOneFile(oldDF, mergeDF, hintFile, &offset, newPos); err != nil {
			mergeFile.Close()
			hintFile.Close()
			return err
		}
	}
	
	mergeFile.Sync()
	mergeFile.Close()
	hintFile.Sync()
	hintFile.Close()
	
	// Reload phase
	// 1. Close all older files
	for _, oldDF := range b.olderFiles {
		oldDF.Close()
		os.Remove(filepath.Join(b.dir, fmt.Sprintf("%d.data", oldDF.ID)))
		os.Remove(filepath.Join(b.dir, fmt.Sprintf("%d.hint", oldDF.ID))) // Remove old hints too
	}
	
	// 2. Rename merge file to 0.data and hint to 0.hint
	finalDataName := filepath.Join(b.dir, "0.data")
	if err := os.Rename(mergeFilename, finalDataName); err != nil {
		return err
	}
	finalHintName := filepath.Join(b.dir, "0.hint")
	if err := os.Rename(hintFilename, finalHintName); err != nil {
		return err
	}
	
	// 3. Clear olderFiles map and add our new one
	b.olderFiles = make(map[int]*data.DataFile)
	newOldFile, err := data.OpenDataFile(b.dir, 0, true)
	if err != nil {
		return err
	}
	b.olderFiles[0] = newOldFile
	
	// 4. Update KeyDir with the new positions (New File ID 0)
	for key, item := range newPos {
		item.FileID = 0
		b.keyDir.Put(key, item)
	}
	
	return nil
}

// mergeOneFile scans a file and writes valid entries to merge file and hint file.
func (b *Bitcask) mergeOneFile(oldDF, mergeDF *data.DataFile, hintFile *os.File, offset *int64, newPos map[string]*index.Item) error {
	var readOffset int64 = 0
	for {
		entry, size, err := oldDF.ReadEntry(readOffset)
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		if entry.Type == data.TypeTombstone {
			// Discard
		} else {
			// Check if this is the latest version
			current, ok := b.keyDir.Get(string(entry.Key))
			if ok && current.FileID == oldDF.ID && current.ValuePos == (readOffset + int64(data.HeaderSize + entry.KeySize)) {
				// Write data
				writeOffset, n, err := mergeDF.Write(entry)
				if err != nil {
					return err
				}
				
				// Write hint
				hint := &data.Hint{
					Timestamp: entry.Timestamp,
					KeySize:   entry.KeySize,
					ValueSize: entry.ValueSize,
					ValuePos:  uint64(writeOffset + int64(data.HeaderSize + entry.KeySize)), // Position of Value
					Key:       entry.Key,
				}
				if _, err := hintFile.Write(hint.Encode()); err != nil {
					return err
				}

				newPos[string(entry.Key)] = &index.Item{
					FileID:    0,
					ValueSize: int64(entry.ValueSize),
					ValuePos:  int64(hint.ValuePos),
					Timestamp: entry.Timestamp,
				}
				
				*offset += n
			}
		}

		readOffset += size
	}
	return nil
}

// Get retrieves a value by key.
func (b *Bitcask) Get(key []byte) ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	item, ok := b.keyDir.Get(string(key))
	if !ok {
		return nil, ErrKeyNotFound
	}

	// Check active file first
	if b.activeFile.ID == item.FileID {
		return b.readValue(b.activeFile, item, key)
	}

	// Check older files
	if df, ok := b.olderFiles[item.FileID]; ok {
		return b.readValue(df, item, key)
	}

	return nil, fmt.Errorf("data file %d not found", item.FileID)
}

func (b *Bitcask) readValue(df *data.DataFile, item *index.Item, key []byte) ([]byte, error) {
	// Calculate the start offset of the Entry.
	// We know ValuePos points to the start of the Value.
	// Entry layout: [Header (HeaderSize)] [Key (KeySize)] [Value (ValueSize)]
	// So ValuePos = EntryOffset + HeaderSize + KeySize
	// EntryOffset = ValuePos - HeaderSize - KeySize
	
	entryOffset := item.ValuePos - int64(data.HeaderSize) - int64(len(key))
	
	entry, _, err := df.ReadEntry(entryOffset)
	if err != nil {
		return nil, err
	}
	return entry.Value, nil
}

// Close closes all open files.
func (b *Bitcask) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.activeFile.Close(); err != nil {
		return err
	}
	for _, df := range b.olderFiles {
		if err := df.Close(); err != nil {
			return err
		}
	}
	return nil
}

// Sync forces the active file to sync to disk.
func (b *Bitcask) Sync() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.activeFile.Sync()
}
