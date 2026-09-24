// Package perf collects measurements about the request pipeline and the host it
// runs on.
//
// It is deliberately collect-only. Nothing here takes part in a decision:
// pipeline handlers are wrapped, never modified, and every value this package
// keeps is produced by observing execution rather than by changing it.
//
// Two kinds of data are kept:
//
//   - Always-on aggregate: a per-stage latency histogram updated with atomics,
//     so the hot path allocates nothing for the statistics themselves.
//   - Sampled detail: the full per-stage breakdown of requests whose engine
//     time crossed a threshold, stored in a bounded ring buffer.
package perf

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// stageTimingsKey is the pipeline Context extra holding this request's stages.
const stageTimingsKey = "perf_stage_timings"

// bucketUS holds histogram upper bounds in microseconds (the last one is open
// ended). The steps are deliberately fine between 0.5ms and 10ms, which is where
// pipeline stages live, so an interpolated percentile does not have to guess
// across a wide bucket.
var bucketUS = [...]int64{
	50, 100, 250, 500, 750,
	1000, 1250, 1500, 1750, 2000, 2250, 2500, 2750, 3000, 3250, 3500, 4000, 4500, 5000,
	6000, 7500,
	10000, 15000, 20000, 35000, 50000, 75000, 100000,
	250000, 500000, 1000000,
}

const (
	defaultSampleCap   = 256
	defaultSlowFloorUS = int64(10000) // 10ms
	defaultPoolHistory = 180          // 30 min at 10s cadence
)

// StageTiming is one measured pipeline stage of a single request.
type StageTiming struct {
	Stage  string `json:"stage"`
	Micros int64  `json:"micros"`
}

// THBreakdown holds the per-op microsecond breakdown of trusted_history for
// one request. All values are zero when the handler did not run.
type THBreakdown struct {
	ResetPhaseUS int64 `json:"reset_phase_us"`
	GetIntUS     int64 `json:"getint_us"`
	LocalUS      int64 `json:"local_us"`
}

// SSBreakdown holds the per-op microsecond breakdown of stable_session for
// one request.
type SSBreakdown struct {
	GetUS     int64  `json:"get_us"`
	LocalUS   int64  `json:"local_us"`
	SetUS     int64  `json:"set_us"`
	SetReason string `json:"set_reason,omitempty"`
}

// RequestSample is the measured breakdown of one request.
type RequestSample struct {
	TS       time.Time     `json:"ts"`
	Host     string        `json:"host"`
	Method   string        `json:"method"`
	Path     string        `json:"path"`
	Action   string        `json:"action"`
	EngineUS int64         `json:"engine_us"`
	TotalUS  int64         `json:"total_us"`
	Phase    string        `json:"phase"`
	Stages   []StageTiming `json:"stages"`

	// Sub-stage breakdowns — zero-valued when the handler did not run or Redis
	// is disabled. These are the fields that let us answer:
	// "stable_session 38ms = Redis GET 37ms + local 0ms + Redis SET 1ms"
	// vs "stable_session 38ms = Redis GET 0.1ms + local 0ms + Redis SET 0.1ms"
	// (the remainder being scheduler stall between stage_start and first Redis call).
	TrustedHistory THBreakdown `json:"trusted_history,omitempty"`
	StableSession  SSBreakdown `json:"stable_session,omitempty"`
}

// StageSummary is the aggregate view of one stage across all requests.
type StageSummary struct {
	Stage string `json:"stage"`
	Calls uint64 `json:"calls"`
	AvgUS int64  `json:"avg_us"`
	P50US int64  `json:"p50_us"`
	P95US int64  `json:"p95_us"`
	MaxUS int64  `json:"max_us"`
}

// EngineStats is the read-only snapshot served to the dashboard.
type EngineStats struct {
	Requests      uint64          `json:"requests"`
	SlowRequests  uint64          `json:"slow_requests"`
	SlowFloorUS   int64           `json:"slow_floor_us"`
	P50US         int64           `json:"p50_us"`
	P95US         int64           `json:"p95_us"`
	P99US         int64           `json:"p99_us"`
	MaxUS         int64           `json:"max_us"`
	UpstreamP50US int64           `json:"upstream_p50_us"`
	UpstreamP95US int64           `json:"upstream_p95_us"`
	UpstreamP99US int64           `json:"upstream_p99_us"`
	UpstreamMaxUS int64           `json:"upstream_max_us"`
	Stages        []StageSummary  `json:"stages"`
	SlowSamples   []RequestSample `json:"slow_samples"`
}

type stageStat struct {
	calls atomic.Uint64
	sumUS atomic.Uint64
	maxUS atomic.Uint64
	hist  []atomic.Uint64
}

func newStageStat() *stageStat {
	return &stageStat{hist: make([]atomic.Uint64, len(bucketUS))}
}

func (s *stageStat) observe(us int64) {
	if us < 0 {
		us = 0
	}
	s.calls.Add(1)
	s.sumUS.Add(uint64(us))
	for {
		cur := s.maxUS.Load()
		if uint64(us) <= cur || s.maxUS.CompareAndSwap(cur, uint64(us)) {
			break
		}
	}

	for i := range bucketUS {
		if us <= bucketUS[i] {
			s.hist[i].Add(1)
			return
		}
	}
	s.hist[len(bucketUS)-1].Add(1)
}

// percentile returns the percentile in microseconds, interpolated inside the
// bucket the rank falls into. Reporting the bucket's upper bound instead would
// over-state the result by up to one bucket step (a median of 2.05ms would read
// as 5ms), which is exactly the kind of number this page must not produce.
func (s *stageStat) percentile(p float64) int64 {
	return percentileFrom(s.hist, s.calls.Load(), s.maximum(), p)
}

// percentileFrom computes a percentile from bucketed counts. Observations are
// assumed to be spread uniformly inside a bucket, which is the standard way to
// read a histogram; the open ended last bucket reports the observed maximum.
func percentileFrom(counts []atomic.Uint64, calls uint64, maximum int64, p float64) int64 {
	if calls == 0 || len(counts) == 0 {
		return 0
	}

	rank := uint64(1)
	if p > 0 {
		rank = uint64(math.Ceil(float64(calls) * p))
	}
	if rank == 0 {
		rank = 1
	}

	var acc uint64
	for i := range counts {
		count := counts[i].Load()
		if count == 0 {
			continue
		}
		if acc+count >= rank {
			if i >= len(bucketUS)-1 {
				return maximum
			}
			lower := int64(0)
			if i > 0 {
				lower = bucketUS[i-1]
			}
			upper := bucketUS[i]
			// Position of the rank inside this bucket, halved to the bucket
			// midpoint for a single observation.
			frac := (float64(rank-acc) - 0.5) / float64(count)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			value := lower + int64(float64(upper-lower)*frac)
			if value > maximum {
				return maximum
			}
			return value
		}
		acc += count
	}
	return maximum
}

func (s *stageStat) maximum() int64 {
	m := s.maxUS.Load()
	if m > uint64(1<<62) {
		return 0
	}
	return int64(m)
}

func (s *stageStat) summary(name string) StageSummary {
	calls := s.calls.Load()
	var avg int64
	if calls > 0 {
		avg = int64(s.sumUS.Load() / calls)
	}
	return StageSummary{
		Stage: name,
		Calls: calls,
		AvgUS: avg,
		P50US: s.percentile(0.50),
		P95US: s.percentile(0.95),
		MaxUS: s.maximum(),
	}
}

// Collector keeps the measurements. The zero value is not usable; call New.
type Collector struct {
	enabled     atomic.Bool
	slowFloorUS atomic.Int64

	requests     atomic.Uint64
	slowRequests atomic.Uint64
	engineHist   []atomic.Uint64
	engineMaxUS  atomic.Uint64

	upstreamHist     []atomic.Uint64
	upstreamMaxUS    atomic.Uint64
	upstreamRequests atomic.Uint64

	mu      sync.RWMutex
	stages  map[string]*stageStat
	samples []RequestSample
	next    int
	filled  bool

	queries      map[string]*queryStat
	queryMu      sync.RWMutex
	querySamples []QuerySample
	queryNext    int
	queryFilled  bool

	redisEnabled    atomic.Bool
	redisOps        map[string]*redisStat
	redisMu         sync.RWMutex
	redisSlow       []RedisOpSample
	redisSlowMu     sync.Mutex
	redisSlowNext   int
	redisSlowFilled bool

	poolHistMu     sync.Mutex
	poolHistory    []PoolSnapshot
	poolHistNext   int
	poolHistFilled bool

	poolMu               sync.Mutex
	poolProvider         func() (map[string]uint64, error)
	redisEnabledProvider func() bool

	sinkMu    sync.Mutex
	sink      func([]HostSample) error
	sinkErr   error
	lastFlush time.Time
	unsent    []HostSample
	flushing  bool

	hostMu     sync.RWMutex
	host       []HostSample
	hostNext   int
	hostFilled bool
	hostCap    int

	stopCh  chan struct{}
	started bool
}

// New builds a collector with the default ring sizes.
func New() *Collector {
	return &Collector{
		stages:       make(map[string]*stageStat),
		samples:      make([]RequestSample, defaultSampleCap),
		queries:      make(map[string]*queryStat),
		querySamples: make([]QuerySample, defaultQuerySamples),
		redisOps:     make(map[string]*redisStat),
		redisSlow:    make([]RedisOpSample, defaultSlowRedisOps),
		poolHistory:  make([]PoolSnapshot, defaultPoolHistory),
		host:         make([]HostSample, defaultHostSamples),
		hostCap:      defaultHostSamples,
		stopCh:       make(chan struct{}),
	}
}
func (c *Collector) Enabled() bool { return c.enabled.Load() }

// SetEnabled turns sampling on or off at runtime.
func (c *Collector) SetEnabled(on bool) { c.enabled.Store(on) }

// SetSlowFloorUS sets the engine duration above which a request's full stage
// breakdown is kept.
func (c *Collector) SetSlowFloorUS(us int64) {
	if us < 0 {
		us = 0
	}
	c.slowFloorUS.Store(us)
}

// StageStat returns (creating on first use) the aggregate for a stage name.
func (c *Collector) StageStat(name string) *stageStat {
	c.mu.RLock()
	s, ok := c.stages[name]
	c.mu.RUnlock()
	if ok {
		return s
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.stages[name]; ok {
		return s
	}
	s = newStageStat()
	c.stages[name] = s
	return s
}

// observeStage records one stage duration for a stage name.
func (c *Collector) observeStage(name string, us int64) {
	if !c.enabled.Load() {
		return
	}
	c.StageStat(name).observe(us)
}

// observeRequest records the whole-request engine duration and, when it crossed
// the slow floor, keeps the sampled breakdown.
func (c *Collector) observeRequest(engineUS, totalUS int64, build func() RequestSample) {
	if !c.enabled.Load() {
		return
	}

	c.requests.Add(1)
	c.engineHistAdd(engineUS)
	for {
		cur := c.engineMaxUS.Load()
		if uint64(engineUS) <= cur || c.engineMaxUS.CompareAndSwap(cur, uint64(engineUS)) {
			break
		}
	}

	if engineUS < c.slowFloorUS.Load() {
		return
	}
	c.slowRequests.Add(1)
	c.pushSample(build())
}

func (c *Collector) engineHistAdd(us int64) {
	if us < 0 {
		us = 0
	}
	if c.engineHist == nil {
		c.mu.Lock()
		if c.engineHist == nil {
			h := make([]atomic.Uint64, len(bucketUS))
			c.engineHist = h
		}
		c.mu.Unlock()
	}
	for i := range bucketUS {
		if us <= bucketUS[i] {
			c.engineHist[i].Add(1)
			return
		}
	}
	c.engineHist[len(bucketUS)-1].Add(1)
}

func (c *Collector) enginePercentile(p float64) int64 {
	return percentileFrom(c.engineHist, c.requests.Load(), int64(c.engineMaxUS.Load()), p)
}

// ObserveUpstream records one upstream (proxy) round-trip duration. Called
// from waf_handler after proxyToUpstream returns. Measurement-only: does not
// affect any WAF decision.
func (c *Collector) ObserveUpstream(us int64) {
	if !c.enabled.Load() {
		return
	}
	if us < 0 {
		us = 0
	}
	if c.upstreamHist == nil {
		c.mu.Lock()
		if c.upstreamHist == nil {
			h := make([]atomic.Uint64, len(bucketUS))
			c.upstreamHist = h
		}
		c.mu.Unlock()
	}
	c.upstreamRequests.Add(1)
	for {
		cur := c.upstreamMaxUS.Load()
		if uint64(us) <= cur || c.upstreamMaxUS.CompareAndSwap(cur, uint64(us)) {
			break
		}
	}
	for i := range bucketUS {
		if us <= bucketUS[i] {
			c.upstreamHist[i].Add(1)
			return
		}
	}
	c.upstreamHist[len(bucketUS)-1].Add(1)
}

func (c *Collector) upstreamPercentile(p float64) int64 {
	return percentileFrom(c.upstreamHist, c.upstreamRequests.Load(), int64(c.upstreamMaxUS.Load()), p)
}

func (c *Collector) pushSample(s RequestSample) {
	c.mu.Lock()
	c.samples[c.next] = s
	c.next++
	if c.next >= len(c.samples) {
		c.next = 0
		c.filled = true
	}
	c.mu.Unlock()
}

// Samples returns the retained request breakdowns, newest first.
func (c *Collector) Samples() []RequestSample {
	c.mu.RLock()
	defer c.mu.RUnlock()

	count := c.next
	if c.filled {
		count = len(c.samples)
	}
	out := make([]RequestSample, 0, count)
	for i := 0; i < count; i++ {
		idx := c.next - 1 - i
		if idx < 0 {
			idx += len(c.samples)
		}
		out = append(out, c.samples[idx])
	}
	return out
}

// EngineStats snapshots the engine aggregates and the retained slow samples.
func (c *Collector) EngineStats() EngineStats {
	stats := EngineStats{
		Requests:      c.requests.Load(),
		SlowRequests:  c.slowRequests.Load(),
		SlowFloorUS:   c.slowFloorUS.Load(),
		P50US:         c.enginePercentile(0.50),
		P95US:         c.enginePercentile(0.95),
		P99US:         c.enginePercentile(0.99),
		MaxUS:         int64(c.engineMaxUS.Load()),
		UpstreamP50US: c.upstreamPercentile(0.50),
		UpstreamP95US: c.upstreamPercentile(0.95),
		UpstreamP99US: c.upstreamPercentile(0.99),
		UpstreamMaxUS: int64(c.upstreamMaxUS.Load()),
		SlowSamples:   c.Samples(),
	}

	c.mu.RLock()
	names := make([]string, 0, len(c.stages))
	for name := range c.stages {
		names = append(names, name)
	}
	statRefs := make(map[string]*stageStat, len(c.stages))
	for name, s := range c.stages {
		statRefs[name] = s
	}
	c.mu.RUnlock()

	for _, name := range names {
		stats.Stages = append(stats.Stages, statRefs[name].summary(name))
	}
	sortStageSummaries(stats.Stages)
	return stats
}

// Reset clears every measurement. Intended for tests and for an explicit
// operator action, never for the request path.
func (c *Collector) Reset() {
	c.mu.Lock()
	c.stages = make(map[string]*stageStat)
	c.samples = make([]RequestSample, defaultSampleCap)
	c.queries = make(map[string]*queryStat)
	c.next = 0
	c.filled = false
	c.engineHist = make([]atomic.Uint64, len(bucketUS))
	c.mu.Unlock()

	c.queryMu.Lock()
	c.querySamples = make([]QuerySample, defaultQuerySamples)
	c.queryNext = 0
	c.queryFilled = false
	c.queryMu.Unlock()

	c.redisMu.Lock()
	c.redisOps = make(map[string]*redisStat)
	c.redisSlow = make([]RedisOpSample, defaultSlowRedisOps)
	c.redisMu.Unlock()

	c.redisSlowMu.Lock()
	c.redisSlowNext = 0
	c.redisSlowFilled = false
	c.redisSlowMu.Unlock()

	c.poolHistMu.Lock()
	c.poolHistory = make([]PoolSnapshot, defaultPoolHistory)
	c.poolHistNext = 0
	c.poolHistFilled = false
	c.poolHistMu.Unlock()

	c.requests.Store(0)
	c.slowRequests.Store(0)
	c.engineMaxUS.Store(0)
	c.upstreamRequests.Store(0)
	c.upstreamMaxUS.Store(0)
	c.mu.Lock()
	if c.upstreamHist != nil {
		c.upstreamHist = make([]atomic.Uint64, len(bucketUS))
	}
	c.mu.Unlock()
}

// QueryStats is the read-only snapshot of query telemetry.
type QueryStats struct {
	Queries  []QuerySummary `json:"queries"`
	Samples  []QuerySample  `json:"samples"`
	Retained int            `json:"retained"`
}

// QueryStats snapshots the per-name aggregates plus the retained samples.
func (c *Collector) QueryStats() QueryStats {
	samples := c.QuerySamples()
	return QueryStats{
		Queries:  c.QuerySummarySnapshot(),
		Samples:  samples,
		Retained: len(samples),
	}
}
