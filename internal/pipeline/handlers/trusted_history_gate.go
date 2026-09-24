package handlers

import (
	"sync"
	"time"
)

const thGateShards = 256

type thGateEntry struct {
	lastSeen time.Time
}

type thGateShard struct {
	mu      sync.Mutex
	entries map[string]thGateEntry
}

type trustedHistoryGate struct {
	shards [thGateShards]thGateShard
}

func newTrustedHistoryGate() *trustedHistoryGate {
	g := &trustedHistoryGate{}
	for i := range g.shards {
		g.shards[i].entries = make(map[string]thGateEntry)
	}
	return g
}

func (g *trustedHistoryGate) shard(ip string) *thGateShard {
	h := uint32(0)
	for i := 0; i < len(ip); i++ {
		h = h*31 + uint32(ip[i])
	}
	return &g.shards[h&(thGateShards-1)]
}

// allow returns true and records the timestamp if cooldown has elapsed since
// the last Redis call for this IP. Returns false if still within cooldown —
// caller should skip the Redis round trip.
func (g *trustedHistoryGate) allow(ip string, cooldown time.Duration) bool {
	s := g.shard(ip)
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[ip]
	if ok && time.Since(e.lastSeen) < cooldown {
		return false
	}
	s.entries[ip] = thGateEntry{lastSeen: time.Now()}
	return true
}

// invalidate removes the gate entry for an IP, forcing the next
// RecordCleanRequest call to hit Redis regardless of the cooldown window.
// Called when an IP is reset due to a violation.
func (g *trustedHistoryGate) invalidate(ip string) {
	s := g.shard(ip)
	s.mu.Lock()
	delete(s.entries, ip)
	s.mu.Unlock()
}
