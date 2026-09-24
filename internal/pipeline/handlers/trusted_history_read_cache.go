package handlers

import (
	"sync"
	"time"
)

const (
	thReadCacheShards  = 256
	thReadCacheTTL     = 200 * time.Millisecond
	thReadCacheCleanup = 30 * time.Second
)

// thReadEntry caches the (kind="ok", count string) result of GetResetAndCount
// for a short window. The "reset" kind is never cached because it is a
// one-shot event that must be consumed from Redis exactly once.
type thReadEntry struct {
	count    string
	cachedAt time.Time
}

type thReadShard struct {
	mu      sync.Mutex
	entries map[string]thReadEntry
}

type trustedHistoryReadCache struct {
	shards [thReadCacheShards]thReadShard
	stopCh chan struct{}
}

func newTrustedHistoryReadCache() *trustedHistoryReadCache {
	c := &trustedHistoryReadCache{stopCh: make(chan struct{})}
	for i := range c.shards {
		c.shards[i].entries = make(map[string]thReadEntry)
	}
	go c.cleanupLoop()
	return c
}

func (c *trustedHistoryReadCache) shard(ip string) *thReadShard {
	h := uint32(0)
	for i := 0; i < len(ip); i++ {
		h = h*31 + uint32(ip[i])
	}
	return &c.shards[h&(thReadCacheShards-1)]
}

// get returns the cached count string and true if a valid entry exists.
func (c *trustedHistoryReadCache) get(ip string) (count string, ok bool) {
	s := c.shard(ip)
	s.mu.Lock()
	e, exists := s.entries[ip]
	s.mu.Unlock()
	if !exists {
		return "", false
	}
	if time.Since(e.cachedAt) > thReadCacheTTL {
		return "", false
	}
	return e.count, true
}

// set stores a count string for an IP.
func (c *trustedHistoryReadCache) set(ip, count string) {
	s := c.shard(ip)
	s.mu.Lock()
	s.entries[ip] = thReadEntry{count: count, cachedAt: time.Now()}
	s.mu.Unlock()
}

// invalidate removes the cached entry for an IP.
// Called on reset or violation to force the next Handle to hit Redis.
func (c *trustedHistoryReadCache) invalidate(ip string) {
	s := c.shard(ip)
	s.mu.Lock()
	delete(s.entries, ip)
	s.mu.Unlock()
}

func (c *trustedHistoryReadCache) stop() {
	select {
	case <-c.stopCh:
	default:
		close(c.stopCh)
	}
}

func (c *trustedHistoryReadCache) cleanupLoop() {
	ticker := time.NewTicker(thReadCacheCleanup)
	defer ticker.Stop()
	for {
		select {
		case <-c.stopCh:
			return
		case now := <-ticker.C:
			for i := range c.shards {
				s := &c.shards[i]
				s.mu.Lock()
				for ip, e := range s.entries {
					if now.Sub(e.cachedAt) > thReadCacheTTL {
						delete(s.entries, ip)
					}
				}
				s.mu.Unlock()
			}
		}
	}
}
