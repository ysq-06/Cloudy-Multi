package plugin

import (
	"sync"
	"time"
)

const (
	maxCacheEntries = 512
	defaultCacheTTL = 5 * time.Minute
	maxCacheTTL     = 24 * time.Hour
)

type cacheEntry struct {
	val       any
	expiresAt time.Time
}

// MemoryCache provides a bounded per-plugin in-memory TTL cache for transient
// keys, WBI salts, and short-lived upstream responses.
type MemoryCache struct {
	mu   sync.RWMutex
	data map[string]cacheEntry
	now  func() time.Time
}

func newMemoryCache() *MemoryCache {
	return &MemoryCache{
		data: make(map[string]cacheEntry),
		now:  time.Now,
	}
}

func (c *MemoryCache) Get(key string) (any, bool) {
	if key == "" {
		return nil, false
	}
	now := c.now()
	c.mu.RLock()
	ent, ok := c.data[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if now.After(ent.expiresAt) {
		c.mu.Lock()
		if cur, exists := c.data[key]; exists && now.After(cur.expiresAt) {
			delete(c.data, key)
		}
		c.mu.Unlock()
		return nil, false
	}
	return ent.val, true
}

func (c *MemoryCache) Set(key string, val any, ttlMs int64) {
	if key == "" {
		return
	}
	if val == nil {
		c.Delete(key)
		return
	}
	ttl := defaultCacheTTL
	if ttlMs > 0 {
		ttl = min(time.Duration(ttlMs)*time.Millisecond, maxCacheTTL)
	}
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.data[key]; !exists && len(c.data) >= maxCacheEntries {
		for k, v := range c.data {
			if now.After(v.expiresAt) {
				delete(c.data, k)
			}
		}
		if len(c.data) >= maxCacheEntries {
			for k := range c.data {
				delete(c.data, k)
				break
			}
		}
	}
	c.data[key] = cacheEntry{
		val:       val,
		expiresAt: now.Add(ttl),
	}
}

func (c *MemoryCache) Delete(key string) {
	if key == "" {
		return
	}
	c.mu.Lock()
	delete(c.data, key)
	c.mu.Unlock()
}

func (c *MemoryCache) Clear() {
	c.mu.Lock()
	c.data = make(map[string]cacheEntry)
	c.mu.Unlock()
}
