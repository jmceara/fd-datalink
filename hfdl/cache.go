package hfdl

import (
	"math"
	"sync"
	"time"
)

// DefaultCacheTTL is how long an aircraft identifier stays tied to its address after it was last seen.
const DefaultCacheTTL = time.Hour

// maxCache bounds the cache whatever the traffic: one ground station frequency has at most 253 identifiers.
const maxCache = 16384

// Cache ties the aircraft identifiers a ground station assigns at log-on (1-253, one set per station and
// frequency) to the aircraft addresses. It is safe for concurrent use: every channel of a receiver shares one.
type Cache struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[cacheKey]cacheEntry
}

type cacheKey struct {
	gs   uint8
	freq int32 // 100 Hz
	id   uint8
}

type cacheEntry struct {
	icao uint32
	seen time.Time
}

// NewCache returns a cache whose entries expire ttl after they were last set or used (DefaultCacheTTL when
// ttl <= 0).
func NewCache(ttl time.Duration) *Cache {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	return &Cache{ttl: ttl, m: map[cacheKey]cacheEntry{}}
}

// SetTTL changes the lifetime of the entries (DefaultCacheTTL when ttl <= 0).
func (c *Cache) SetTTL(ttl time.Duration) {
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	c.mu.Lock()
	c.ttl = ttl
	c.mu.Unlock()
}

func key(gs uint8, freqKHz float64, id uint8) cacheKey {
	return cacheKey{gs: gs, freq: int32(math.Round(freqKHz * 10)), id: id}
}

// Set records that station gs assigned identifier id to icao on frequency freqKHz. An earlier holder of the
// address on that frequency is dropped.
func (c *Cache) Set(gs uint8, freqKHz float64, id uint8, icao uint32, now time.Time) {
	if id == 0 || id >= 0xFE {
		return
	}
	k := key(gs, freqKHz, id)
	c.mu.Lock()
	defer c.mu.Unlock()
	for o, e := range c.m {
		if e.icao == icao && o.gs == k.gs && o.freq == k.freq {
			delete(c.m, o)
		}
	}
	if len(c.m) >= maxCache {
		c.expire(now)
	}
	if len(c.m) >= maxCache {
		return
	}
	c.m[k] = cacheEntry{icao: icao, seen: now}
}

// Get returns the address tied to identifier id of station gs on freqKHz, and renews the entry.
func (c *Cache) Get(gs uint8, freqKHz float64, id uint8, now time.Time) (uint32, bool) {
	k := key(gs, freqKHz, id)
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok {
		return 0, false
	}
	if now.Sub(e.seen) > c.ttl {
		delete(c.m, k)
		return 0, false
	}
	e.seen = now
	c.m[k] = e
	return e.icao, true
}

// Drop forgets icao on station gs and frequency freqKHz (a log-off).
func (c *Cache) Drop(gs uint8, freqKHz float64, icao uint32) {
	k := key(gs, freqKHz, 0)
	c.mu.Lock()
	defer c.mu.Unlock()
	for o, e := range c.m {
		if e.icao == icao && o.gs == k.gs && o.freq == k.freq {
			delete(c.m, o)
		}
	}
}

// Expire removes the entries older than the TTL; call it now and then (once a minute is plenty).
func (c *Cache) Expire(now time.Time) {
	c.mu.Lock()
	c.expire(now)
	c.mu.Unlock()
}

func (c *Cache) expire(now time.Time) {
	for k, e := range c.m {
		if now.Sub(e.seen) > c.ttl {
			delete(c.m, k)
		}
	}
}

// Len is the number of entries.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}
