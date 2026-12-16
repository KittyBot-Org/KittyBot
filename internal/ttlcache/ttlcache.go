// Package ttlcache keeps what is slow to look up for a while.
package ttlcache

import (
	"sync"
	"time"
)

// Cache keeps values for a while, loading each key once at a time.
type Cache[K comparable, V any] struct {
	ttl time.Duration
	// stale is how long after ttl GetStale still answers with an old value.
	stale time.Duration

	mu      sync.Mutex
	entries map[K]*entry[V]
}

type entry[V any] struct {
	// ready is closed once value and err are set.
	ready   chan struct{}
	value   V
	err     error
	expires time.Time
	// old is what was there before and usable until oldUntil, for GetStale while this one loads. Both never change.
	old      V
	oldUntil time.Time
}

func (e *entry[V]) loaded() bool {
	select {
	case <-e.ready:
		return true
	default:
		return false
	}
}

// New makes a cache that keeps values for ttl.
func New[K comparable, V any](ttl time.Duration) *Cache[K, V] {
	return NewStale[K, V](ttl, 0)
}

// NewStale makes a cache that keeps values for ttl, and for stale longer for GetStale.
func NewStale[K comparable, V any](ttl time.Duration, stale time.Duration) *Cache[K, V] {
	return &Cache[K, V]{ttl: ttl, stale: stale, entries: map[K]*entry[V]{}}
}

// Get returns the cached value, or loads it. Concurrent gets of the same key wait for one load, so load shouldn't end with
// the request that happened to ask first. Failed loads aren't cached.
func (c *Cache[K, V]) Get(key K, load func() (V, error)) (V, error) {
	e, start := c.entry(key)
	if start {
		c.load(key, e, load)
	}
	<-e.ready
	return e.value, e.err
}

// GetStale is Get, but when the value ran out not long ago it returns the old one right away and loads the new one
// meanwhile, for the next time.
func (c *Cache[K, V]) GetStale(key K, load func() (V, error)) (V, error) {
	e, start := c.entry(key)
	if !e.loaded() && time.Now().Before(e.oldUntil) {
		if start {
			go c.load(key, e, load)
		}
		return e.old, nil
	}
	if start {
		c.load(key, e, load)
	}
	<-e.ready
	return e.value, e.err
}

// entry returns the key's entry, and whether the caller has to load it.
func (c *Cache[K, V]) entry(key K) (*entry[V], bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	current := c.entries[key]
	if current != nil && (!current.loaded() || now.Before(current.expires) && current.err == nil) {
		return current, false
	}
	// Drop what ran out while holding the lock anyway, so the cache doesn't grow forever.
	for k, e := range c.entries {
		if e.loaded() && now.After(e.expires.Add(c.stale)) {
			delete(c.entries, k)
		}
	}
	e := &entry[V]{ready: make(chan struct{})}
	if current != nil && current.err == nil {
		e.old, e.oldUntil = current.value, current.expires.Add(c.stale)
	}
	c.entries[key] = e
	return e, true
}

func (c *Cache[K, V]) load(key K, e *entry[V], load func() (V, error)) {
	value, err := load()
	c.mu.Lock()
	defer c.mu.Unlock()
	e.value, e.err = value, err
	e.expires = time.Now().Add(c.ttl)
	if err != nil && c.entries[key] == e {
		delete(c.entries, key)
	}
	close(e.ready)
}

// ForgetFunc drops every key that match is true for, and returns whether there was one. Values that load right now are
// dropped too, since they may be from before whatever changed. Whoever waits for them still gets them.
func (c *Cache[K, V]) ForgetFunc(match func(key K, value V) bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	found := false
	for key, e := range c.entries {
		value := e.old
		if e.loaded() {
			value = e.value
		}
		if match(key, value) {
			delete(c.entries, key)
			found = true
		}
	}
	return found
}

// Refresh replaces the key's value with one that came along some other way, if it is in the cache at all. It returns what
// was there before.
func (c *Cache[K, V]) Refresh(key K, value V) (before V, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.entries[key]
	if current == nil {
		return before, false
	}
	before = current.old
	if current.loaded() {
		before = current.value
	}
	// What loads right now may be older than this, so it doesn't replace it.
	fresh := &entry[V]{ready: make(chan struct{}), value: value, expires: time.Now().Add(c.ttl)}
	close(fresh.ready)
	c.entries[key] = fresh
	return before, true
}

// Forget drops the key, so the next get loads it again.
func (c *Cache[K, V]) Forget(key K) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}
