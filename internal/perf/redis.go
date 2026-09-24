package perf

import (
	"context"
	"errors"
	"os"
	"sort"
	"sync/atomic"
	"time"
)

// Redis op observation statuses.
const (
	RedisOK      = "ok"
	RedisTimeout = "timeout"
	RedisError   = "error"
)

// defaultSlowRedisOps keeps the most recent slow Redis operations.
const defaultSlowRedisOps = 128

// redisSlowFloor is the duration above which a Redis op is kept as a raw sample.
const redisSlowFloor = 2 * time.Millisecond

// RedisOpSample is one observed Redis command.
type RedisOpSample struct {
	TS         time.Time `json:"ts"`
	Op         string    `json:"op"`
	DurationUS int64     `json:"duration_us"`
	CmdUS      int64     `json:"cmd_us,omitempty"`
	PoolWaitUS int64     `json:"pool_wait_us,omitempty"`
	Status     string    `json:"status"`
	Error      string    `json:"error"`
}

// RedisOpSummary aggregates one command name.
type RedisOpSummary struct {
	Op         string    `json:"op"`
	Calls      uint64    `json:"calls"`
	Errors     uint64    `json:"errors"`
	Timeouts   uint64    `json:"timeouts"`
	AvgUS      int64     `json:"avg_us"`
	P50US      int64     `json:"p50_us"`
	P95US      int64     `json:"p95_us"`
	MaxUS      int64     `json:"max_us"`
	AvgCmdUS   int64     `json:"avg_cmd_us,omitempty"`
	MaxCmdUS   int64     `json:"max_cmd_us,omitempty"`
	LastError  string    `json:"last_error"`
	LastSeenTS time.Time `json:"last_seen"`
}

// PoolSnapshot is one point-in-time reading of the go-redis pool counters.
type PoolSnapshot struct {
	TS         time.Time `json:"ts"`
	TotalConns uint64    `json:"total_conns"`
	IdleConns  uint64    `json:"idle_conns"`
	StaleConns uint64    `json:"stale_conns"`
	Hits       uint64    `json:"hits"`
	Misses     uint64    `json:"misses"`
	Timeouts   uint64    `json:"timeouts"`
}

// RedisStats is the read-only snapshot served to the dashboard.
type RedisStats struct {
	Enabled     bool              `json:"enabled"`
	Ops         []RedisOpSummary  `json:"ops"`
	SlowOps     []RedisOpSample   `json:"slow_ops"`
	Pool        map[string]uint64 `json:"pool"`
	PoolErr     string            `json:"pool_error"`
	PoolHistory []PoolSnapshot    `json:"pool_history"`
	Collected   int               `json:"collected"`
}

type redisStat struct {
	errors   atomic.Uint64
	timeouts atomic.Uint64
	lastSeen atomic.Int64
	hist     *stageStat
	cmdHist  *stageStat
	lastErr  atomic.Pointer[string]
}

// pendingTotal is unused; pool wait is derived by patching the slow-ops ring
// in ObserveRedisCmdDuration without per-goroutine tracking.

// SetRedisEnabled marks whether the Redis-backed cache is currently enabled.
func (c *Collector) SetRedisEnabled(on bool) { c.redisEnabled.Store(on) }

// SetRedisEnabledProvider registers a function reporting whether the
// Redis-backed cache is currently enabled.
func (c *Collector) SetRedisEnabledProvider(fn func() bool) {
	c.poolMu.Lock()
	c.redisEnabledProvider = fn
	c.poolMu.Unlock()
}

// SetPoolProvider registers a function returning go-redis pool counters.
func (c *Collector) SetPoolProvider(fn func() (map[string]uint64, error)) {
	c.poolMu.Lock()
	c.poolProvider = fn
	c.poolMu.Unlock()
}

// ObserveRedisOp records one Redis command total duration (pool wait + command
// execution). This is called from the wrapper in redis_client.go using the
// timer that starts before client.Get/Set/etc.
func (c *Collector) ObserveRedisOp(op string, d time.Duration, err error) {
	if !c.enabled.Load() || op == "" {
		return
	}

	status := RedisOK
	errText := ""
	if err != nil {
		errText = err.Error()
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			status = RedisTimeout
		} else {
			status = RedisError
		}
	}

	stat := c.redisStatFor(op)
	stat.hist.observe(d.Microseconds())
	stat.lastSeen.Store(time.Now().UnixNano())

	switch status {
	case RedisTimeout:
		stat.timeouts.Add(1)
		stat.errors.Add(1)
	case RedisError:
		stat.errors.Add(1)
	}

	if errText != "" {
		msg := errText
		stat.lastErr.Store(&msg)
	}

	if d >= redisSlowFloor {
		c.pushRedisOp(RedisOpSample{
			TS:         time.Now(),
			Op:         op,
			DurationUS: d.Microseconds(),
			Status:     status,
			Error:      errText,
		})
	}
}

// ObserveRedisCmdDuration records the command-only execution time reported by
// the ProcessHook (after pool checkout). The total duration for the same op is
// already recorded by ObserveRedisOp; the difference is pool wait time.
// This updates the cmdHist on the redisStat and, when slow, patches the most
// recent slow sample for the same op with the cmd_us / pool_wait_us breakdown.
func (c *Collector) ObserveRedisCmdDuration(op string, cmdDuration time.Duration, err error) {
	if !c.enabled.Load() || op == "" {
		return
	}
	stat := c.redisStatFor(op)
	stat.cmdHist.observe(cmdDuration.Microseconds())

	if cmdDuration < redisSlowFloor {
		return
	}
	cmdUS := cmdDuration.Microseconds()
	c.redisSlowMu.Lock()
	count := c.redisSlowNext
	if c.redisSlowFilled {
		count = len(c.redisSlow)
	}
	for i := 0; i < count; i++ {
		idx := c.redisSlowNext - 1 - i
		if idx < 0 {
			idx += len(c.redisSlow)
		}
		if c.redisSlow[idx].Op == op && c.redisSlow[idx].CmdUS == 0 {
			c.redisSlow[idx].CmdUS = cmdUS
			if c.redisSlow[idx].DurationUS > cmdUS {
				c.redisSlow[idx].PoolWaitUS = c.redisSlow[idx].DurationUS - cmdUS
			}
			break
		}
	}
	c.redisSlowMu.Unlock()
}

// RecordPoolSnapshot samples the pool counters and pushes them into the history
// ring. Called from the host sampler goroutine (every 10 s).
func (c *Collector) RecordPoolSnapshot() {
	c.poolMu.Lock()
	provider := c.poolProvider
	c.poolMu.Unlock()
	if provider == nil {
		return
	}
	pool, err := provider()
	if err != nil || pool == nil {
		return
	}
	snap := PoolSnapshot{
		TS:         time.Now(),
		TotalConns: pool["total_conns"],
		IdleConns:  pool["idle_conns"],
		StaleConns: pool["stale_conns"],
		Hits:       pool["hits"],
		Misses:     pool["misses"],
		Timeouts:   pool["timeouts"],
	}
	c.poolHistMu.Lock()
	c.poolHistory[c.poolHistNext] = snap
	c.poolHistNext++
	if c.poolHistNext >= len(c.poolHistory) {
		c.poolHistNext = 0
		c.poolHistFilled = true
	}
	c.poolHistMu.Unlock()
}

// PoolHistory returns the retained pool snapshots, oldest first.
func (c *Collector) PoolHistory() []PoolSnapshot {
	c.poolHistMu.Lock()
	defer c.poolHistMu.Unlock()
	count := c.poolHistNext
	if c.poolHistFilled {
		count = len(c.poolHistory)
	}
	out := make([]PoolSnapshot, 0, count)
	for i := 0; i < count; i++ {
		idx := c.poolHistNext - count + i
		if idx < 0 {
			idx += len(c.poolHistory)
		}
		out = append(out, c.poolHistory[idx])
	}
	return out
}

func (c *Collector) redisStatFor(op string) *redisStat {
	c.redisMu.RLock()
	s, ok := c.redisOps[op]
	c.redisMu.RUnlock()
	if ok {
		return s
	}

	c.redisMu.Lock()
	defer c.redisMu.Unlock()
	if existing, ok := c.redisOps[op]; ok {
		return existing
	}
	s = &redisStat{hist: newStageStat(), cmdHist: newStageStat()}
	c.redisOps[op] = s
	return s
}

func (c *Collector) pushRedisOp(sample RedisOpSample) {
	c.redisSlowMu.Lock()
	c.redisSlow[c.redisSlowNext] = sample
	c.redisSlowNext++
	if c.redisSlowNext >= len(c.redisSlow) {
		c.redisSlowNext = 0
		c.redisSlowFilled = true
	}
	c.redisSlowMu.Unlock()
}

// RedisSlowOps returns the retained slow Redis operations, newest first.
func (c *Collector) RedisSlowOps() []RedisOpSample {
	c.redisSlowMu.Lock()
	defer c.redisSlowMu.Unlock()

	count := c.redisSlowNext
	if c.redisSlowFilled {
		count = len(c.redisSlow)
	}
	out := make([]RedisOpSample, 0, count)
	for i := 0; i < count; i++ {
		idx := c.redisSlowNext - 1 - i
		if idx < 0 {
			idx += len(c.redisSlow)
		}
		out = append(out, c.redisSlow[idx])
	}
	return out
}

// RedisStats snapshots the Redis command aggregates plus the pool counters.
func (c *Collector) RedisStats() RedisStats {
	c.redisMu.RLock()
	stats := make(map[string]*redisStat, len(c.redisOps))
	for op, s := range c.redisOps {
		stats[op] = s
	}
	c.redisMu.RUnlock()

	out := RedisStats{
		Enabled:     c.redisEnabled.Load(),
		SlowOps:     c.RedisSlowOps(),
		Pool:        map[string]uint64{},
		PoolHistory: c.PoolHistory(),
	}

	for op, s := range stats {
		summary := RedisOpSummary{
			Op:        op,
			Calls:     s.hist.calls.Load(),
			Errors:    s.errors.Load(),
			Timeouts:  s.timeouts.Load(),
			AvgUS:     s.hist.summary(op).AvgUS,
			P50US:     s.hist.percentile(0.50),
			P95US:     s.hist.percentile(0.95),
			MaxUS:     s.hist.maximum(),
			LastError: errorText(s.lastErr.Load()),
		}
		if cmdCalls := s.cmdHist.calls.Load(); cmdCalls > 0 {
			summary.AvgCmdUS = int64(s.cmdHist.sumUS.Load() / cmdCalls)
			summary.MaxCmdUS = s.cmdHist.maximum()
		}
		if at := s.lastSeen.Load(); at > 0 {
			summary.LastSeenTS = time.Unix(0, at)
		}
		out.Ops = append(out.Ops, summary)
	}
	out.Collected = len(out.Ops)
	sort.Slice(out.Ops, func(i, j int) bool {
		if out.Ops[i].P95US != out.Ops[j].P95US {
			return out.Ops[i].P95US > out.Ops[j].P95US
		}
		return out.Ops[i].Op < out.Ops[j].Op
	})

	c.poolMu.Lock()
	provider := c.poolProvider
	enabledProvider := c.redisEnabledProvider
	c.poolMu.Unlock()
	if enabledProvider != nil {
		out.Enabled = enabledProvider()
	}
	if provider != nil {
		pool, err := provider()
		if err != nil {
			out.PoolErr = err.Error()
		} else if pool != nil {
			out.Pool = pool
		}
	}

	return out
}

func errorText(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// SetRedisEnabled marks the process-wide collector.
func SetRedisEnabled(on bool) { defaultCollector.SetRedisEnabled(on) }

// SetPoolProvider registers the pool provider on the process-wide collector.
func SetPoolProvider(fn func() (map[string]uint64, error)) { defaultCollector.SetPoolProvider(fn) }

// SetRedisEnabledProvider registers the enabled provider on the process-wide collector.
func SetRedisEnabledProvider(fn func() bool) { defaultCollector.SetRedisEnabledProvider(fn) }

// ObserveRedisOp records on the process-wide collector.
func ObserveRedisOp(op string, d time.Duration, err error) {
	defaultCollector.ObserveRedisOp(op, d, err)
}

// ObserveRedisCmdDuration records command-only duration on the process-wide collector.
func ObserveRedisCmdDuration(op string, d time.Duration, err error) {
	defaultCollector.ObserveRedisCmdDuration(op, d, err)
}

// SnapshotRedis returns the Redis telemetry of the process-wide collector.
func SnapshotRedis() RedisStats { return defaultCollector.RedisStats() }
