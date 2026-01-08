package index

import "sync"

// Item represents a location of a value on disk.
type Item struct {
	FileID      int
	ValueSize   int64
	ValuePos    int64
	Timestamp   uint64
}

// KeyDir is the concurrent in-memory index struct.
type KeyDir struct {
	mu    sync.RWMutex
	index map[string]*Item
}

// NewKeyDir initializes a new KeyDir.
func NewKeyDir() *KeyDir {
	return &KeyDir{
		index: make(map[string]*Item),
	}
}

// Put adds or updates an item in the index.
func (kd *KeyDir) Put(key string, item *Item) {
	kd.mu.Lock()
	defer kd.mu.Unlock()
	kd.index[key] = item
}

// Get retrieves an item from the index.
func (kd *KeyDir) Get(key string) (*Item, bool) {
	kd.mu.RLock()
	defer kd.mu.RUnlock()
	item, ok := kd.index[key]
	return item, ok
}

// Delete removes an item from the index.
func (kd *KeyDir) Delete(key string) {
	kd.mu.Lock()
	defer kd.mu.Unlock()
	delete(kd.index, key)
}

// Len returns the number of items in the index.
func (kd *KeyDir) Len() int {
	kd.mu.RLock()
	defer kd.mu.RUnlock()
	return len(kd.index)
}

// List returns all keys in the index.
func (kd *KeyDir) List() []string {
	kd.mu.RLock()
	defer kd.mu.RUnlock()
	keys := make([]string, 0, len(kd.index))
	for k := range kd.index {
		keys = append(keys, k)
	}
	return keys
}
