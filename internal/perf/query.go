package perf

import (
	"sort"
	"sync/atomic"
	"time"
)

// Query sample sources.
const (
	SourceClickHouse = "clickhouse"
	SourceCache      = "cache"
)

// Query sample statuses.
const (
	StatusOK    = "ok"
	StatusError = "error"
	StatusHit   = "hit"
	StatusMiss  = "miss"
)

// defaultQuerySamples keeps the most recent query observations.
const defaultQuerySamples = 256

// QuerySample is one observed query or cache lookup.
type QuerySample struct {
	TS         time.Time `json:"ts"`
	Name       string    `json:"name"`
	Source     string    `json:"source"`
	Range      string    `json:"range"`
	AppID      string    `json:"app_id"`
	DurationUS int64     `json:"duration_us"`
	RowsRead   uint64    `json:"rows_read"`
	BytesRead  uint64    `json:"bytes_read"`
	ResultRows uint64    `json:"result_rows"`
	Status     string    `json:"status"`
	Error      string    `json:"error"`
}

// QuerySummary aggregates one name across all observations.
type QuerySummary struct {
	Name       string    `json:"name"`
	Source     string    `json:"source"`
	Calls      uint64    `json:"calls"`
	Errors     uint64    `json:"errors"`
	Hits       uint64    `json:"hits"`
	Misses     uint64    `json:"misses"`
	HitRatePct float64   `json:"hit_rate_pct"`
	AvgUS      int64     `json:"avg_us"`
	P50US      int64     `json:"p50_us"`
	P95US      int64     `json:"p95_us"`
	MaxUS      int64     `json:"max_us"`
	RowsRead   uint64    `json:"rows_read"`
	BytesRead  uint64    `json:"bytes_read"`
	ResultRows uint64    `json:"result_rows"`
	LastSeenTS time.Time `json:"last_seen"`
}

type queryStat struct {
	hits       atomic.Uint64
	misses     atomic.Uint64
	errors     atomic.Uint64
	rowsRead   atomic.Uint64
	bytesRead  atomic.Uint64
	resultRows atomic.Uint64
	lastSeen   atomic.Int64 // unix nano
	hist       *stageStat
}

// ObserveQuery records one query or cache lookup. It is safe to call from any
// goroutine and does no I/O.
func (c *Collector) ObserveQuery(s QuerySample) {
	if !c.enabled.Load() {
		return
	}
	if s.TS.IsZero() {
		s.TS = time.Now()
	}

	c.observeQueryStat(s)
	c.pushQuerySample(s)
}

func (c *Collector) observeQueryStat(s QuerySample) {
	stat := c.QueryStat(s.Name)
	stat.hist.observe(s.DurationUS)
	stat.rowsRead.Add(s.RowsRead)
	stat.bytesRead.Add(s.BytesRead)
	stat.resultRows.Add(s.ResultRows)
	stat.lastSeen.Store(s.TS.UnixNano())

	switch s.Status {
	case StatusHit:
		stat.hits.Add(1)
	case StatusMiss:
		stat.misses.Add(1)
	case StatusError:
		stat.errors.Add(1)
	}
}

// QueryStat returns (creating on first use) the aggregate for a name.
func (c *Collector) QueryStat(name string) *queryStat {
	c.mu.RLock()
	s, ok := c.queries[name]
	c.mu.RUnlock()
	if ok {
		return s
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.queries[name]; ok {
		return existing
	}
	s = &queryStat{hist: newStageStat()}
	c.queries[name] = s
	return s
}

func (c *Collector) pushQuerySample(s QuerySample) {
	c.queryMu.Lock()
	c.querySamples[c.queryNext] = s
	c.queryNext++
	if c.queryNext >= len(c.querySamples) {
		c.queryNext = 0
		c.queryFilled = true
	}
	c.queryMu.Unlock()
}

// QuerySamples returns the retained query observations, newest first.
func (c *Collector) QuerySamples() []QuerySample {
	c.queryMu.RLock()
	defer c.queryMu.RUnlock()

	count := c.queryNext
	if c.queryFilled {
		count = len(c.querySamples)
	}
	out := make([]QuerySample, 0, count)
	for i := 0; i < count; i++ {
		idx := c.queryNext - 1 - i
		if idx < 0 {
			idx += len(c.querySamples)
		}
		out = append(out, c.querySamples[idx])
	}
	return out
}

// QuerySummarySnapshot returns per-name aggregates, busiest first.
func (c *Collector) QuerySummarySnapshot() []QuerySummary {
	c.mu.RLock()
	stats := make(map[string]*queryStat, len(c.queries))
	for name, s := range c.queries {
		stats[name] = s
	}
	c.mu.RUnlock()

	out := make([]QuerySummary, 0, len(stats))
	for name, s := range stats {
		calls := s.hist.calls.Load()
		summary := QuerySummary{
			Name:       name,
			Calls:      calls,
			Errors:     s.errors.Load(),
			Hits:       s.hits.Load(),
			Misses:     s.misses.Load(),
			AvgUS:      s.hist.summary(name).AvgUS,
			P50US:      s.hist.percentile(0.50),
			P95US:      s.hist.percentile(0.95),
			MaxUS:      s.hist.maximum(),
			RowsRead:   s.rowsRead.Load(),
			BytesRead:  s.bytesRead.Load(),
			ResultRows: s.resultRows.Load(),
		}
		if at := s.lastSeen.Load(); at > 0 {
			summary.LastSeenTS = time.Unix(0, at)
		}
		if total := summary.Hits + summary.Misses; total > 0 {
			summary.HitRatePct = float64(summary.Hits) / float64(total) * 100
		}
		out = append(out, summary)
	}
	sortQuerySummaries(out)
	return out
}

func sortQuerySummaries(items []QuerySummary) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].P95US != items[j].P95US {
			return items[i].P95US > items[j].P95US
		}
		return items[i].Name < items[j].Name
	})
}
