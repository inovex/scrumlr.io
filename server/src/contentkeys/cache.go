package contentkeys

import (
	"container/list"
	"sync"
	"time"

	"uuid"

	"scrumlr.io/server/contentcrypto"
)

// cachedKey is the unwrapped data key of a board. Seal and Open use the key under the read lock; evicting
// takes the write lock, so a key is never overwritten while it is in use.
type cachedKey struct {
	mu         sync.RWMutex
	dek        []byte
	dekVersion uint32
	zeroed     bool

	board    uuid.UUID
	loadedAt time.Time
	elem     *list.Element
}

// use runs fn with the key unless it was overwritten meanwhile; it reports whether fn ran.
func (k *cachedKey) use(fn func(dek []byte, dekVersion uint32)) bool {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.zeroed {
		return false
	}
	fn(k.dek, k.dekVersion)
	return true
}

// zero overwrites the key after all current users are done.
func (k *cachedKey) zero() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.zeroed {
		return
	}
	contentcrypto.Zero(k.dek)
	k.zeroed = true
}

// keyCache holds the data keys of up to size boards for ttl each; the oldest key is evicted first.
type keyCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	size    int
	now     func() time.Time
	entries map[uuid.UUID]*cachedKey
	order   *list.List // oldest first
}

func newKeyCache(ttl time.Duration, size int, now func() time.Time) *keyCache {
	return &keyCache{ttl: ttl, size: size, now: now, entries: map[uuid.UUID]*cachedKey{}, order: list.New()}
}

// get returns the key of the board, or nil when it is not cached or expired. An expired key is overwritten.
func (c *keyCache) get(board uuid.UUID) *cachedKey {
	c.mu.Lock()
	k, ok := c.entries[board]
	if !ok {
		c.mu.Unlock()
		return nil
	}
	if c.now().Sub(k.loadedAt) < c.ttl {
		c.mu.Unlock()
		return k
	}
	c.removeLocked(k)
	c.mu.Unlock()
	k.zero()
	return nil
}

// put caches the key and returns the cached key of the board: a key that is already cached and valid wins and
// the given buffer is overwritten. Keys evicted to make room are overwritten.
func (c *keyCache) put(board uuid.UUID, dek []byte, dekVersion uint32) *cachedKey {
	var evicted []*cachedKey
	defer func() {
		for _, k := range evicted {
			k.zero()
		}
	}()

	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if existing, ok := c.entries[board]; ok {
		if now.Sub(existing.loadedAt) < c.ttl {
			contentcrypto.Zero(dek)
			return existing
		}
		c.removeLocked(existing)
		evicted = append(evicted, existing)
	}
	for len(c.entries) >= c.size {
		oldest := c.order.Front().Value.(*cachedKey)
		c.removeLocked(oldest)
		evicted = append(evicted, oldest)
	}
	k := &cachedKey{dek: dek, dekVersion: dekVersion, board: board, loadedAt: now}
	k.elem = c.order.PushBack(k)
	c.entries[board] = k
	return k
}

// forget removes the key of the board and overwrites it.
func (c *keyCache) forget(board uuid.UUID) {
	c.mu.Lock()
	k, ok := c.entries[board]
	if ok {
		c.removeLocked(k)
	}
	c.mu.Unlock()
	if ok {
		k.zero()
	}
}

// clear removes and overwrites all keys.
func (c *keyCache) clear() {
	c.mu.Lock()
	all := make([]*cachedKey, 0, len(c.entries))
	for _, k := range c.entries {
		all = append(all, k)
	}
	c.entries = map[uuid.UUID]*cachedKey{}
	c.order.Init()
	c.mu.Unlock()
	for _, k := range all {
		k.zero()
	}
}

func (c *keyCache) removeLocked(k *cachedKey) {
	delete(c.entries, k.board)
	c.order.Remove(k.elem)
}
