package handlers

import (
	"sync"
	"time"
)

const (
	ssL1Shards  = 256
	ssL1TTL     = 30 * time.Second
	ssL1Cleanup = 5 * time.Minute
)

type ssL1Entry struct {
	value    string
	cachedAt time.Time
}

type ssL1Shard struct {
	mu      sync.Mutex
	entries map[string]ssL1Entry
}

type stableSessionL1 struct {
	shards [ssL1Shards]ssL1Shard
	stopCh chan struct{}
}

func newStableSessionL1() *stableSessionL1 {
	c := &stableSessionL1{stopCh: make(chan struct{})}
	for i := range c.shards {
		c.shards[i].entries = make(map[string]ssL1Entry)
	}
	go c.cleanupLoop()
	return c
}

func (c *stableSessionL1) shard(ip string) *ssL1Shard {
	h := uint32(0)
	for i := 0; i < len(ip); i++ {
		h = h*31 + uint32(ip[i])
	}
	return &c.shards[h&(ssL1Shards-1)]
}

func (c *stableSessionL1) get(ip string) (value string, ok bool) {
	s := c.shard(ip)
	s.mu.Lock()
	e, exists := s.entries[ip]
	s.mu.Unlock()
	if !exists {
		return "", false
	}
	if time.Since(e.cachedAt) > ssL1TTL {
		return "", false
	}
	return e.value, true
}

func (c *stableSessionL1) set(ip, value string) {
	s := c.shard(ip)
	s.mu.Lock()
	s.entries[ip] = ssL1Entry{value: value, cachedAt: time.Now()}
	s.mu.Unlock()
}

func (c *stableSessionL1) del(ip string) {
	s := c.shard(ip)
	s.mu.Lock()
	delete(s.entries, ip)
	s.mu.Unlock()
}

func (c *stableSessionL1) stop() {
	select {
	case <-c.stopCh:
	default:
		close(c.stopCh)
	}
}

func (c *stableSessionL1) cleanupLoop() {
	ticker := time.NewTicker(ssL1Cleanup)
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
					if now.Sub(e.cachedAt) > ssL1TTL {
						delete(s.entries, ip)
					}
				}
				s.mu.Unlock()
			}
		}
	}
}
