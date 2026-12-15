package backend

import (
	"sync"
	"time"
)

// ttlCache keeps values for a while, loading each key once at a time.
type ttlCache[K comparable, V any] struct {
	ttl time.Duration

	mu      sync.Mutex
	entries map[K]*ttlEntry[V]
}

type ttlEntry[V any] struct {
	// ready is closed once value and err are set.
	ready   chan struct{}
	value   V
	err     error
	expires time.Time
}

func newTTLCache[K comparable, V any](ttl time.Duration) *ttlCache[K, V] {
	return &ttlCache[K, V]{ttl: ttl, entries: map[K]*ttlEntry[V]{}}
}

// get returns the cached value, or loads it. Concurrent gets of the same key wait for one load.
// Failed loads aren't cached.
func (c *ttlCache[K, V]) get(key K, load func() (V, error)) (V, error) {
	c.mu.Lock()
	now := time.Now()
	if entry, ok := c.entries[key]; ok {
		select {
		case <-entry.ready:
			if now.Before(entry.expires) && entry.err == nil {
				c.mu.Unlock()
				return entry.value, nil
			}
		default:
			c.mu.Unlock()
			<-entry.ready
			return entry.value, entry.err
		}
	}
	// Drop what ran out while holding the lock anyway, so the cache doesn't grow forever.
	for k, entry := range c.entries {
		select {
		case <-entry.ready:
			if now.After(entry.expires) {
				delete(c.entries, k)
			}
		default:
		}
	}
	entry := &ttlEntry[V]{ready: make(chan struct{})}
	c.entries[key] = entry
	c.mu.Unlock()

	entry.value, entry.err = load()
	entry.expires = time.Now().Add(c.ttl)
	close(entry.ready)
	if entry.err != nil {
		c.mu.Lock()
		if c.entries[key] == entry {
			delete(c.entries, key)
		}
		c.mu.Unlock()
	}
	return entry.value, entry.err
}

// forget drops the key, so the next get loads it again.
func (c *ttlCache[K, V]) forget(key K) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}
