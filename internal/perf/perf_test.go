package perf

import (
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/iodesk/VibesWAF/internal/pipeline"
)

func newTestContext() *pipeline.Context {
	return &pipeline.Context{
		Request: httptest.NewRequest("GET", "https://example.test/api/items", nil),
		Action:  "allow",
	}
}

func testCollector() *Collector {
	c := New()
	c.SetEnabled(true)
	c.SetSlowFloorUS(defaultSlowFloorUS)
	return c
}

func TestStageHistogramPercentiles(t *testing.T) {
	c := testCollector()

	// 100 observations: 1..100 ms.
	for i := 1; i <= 100; i++ {
		c.observeStage("custom_rules", int64(i)*1000)
	}

	summary := c.StageStat("custom_rules").summary("custom_rules")

	if summary.Calls != 100 {
		t.Fatalf("Calls = %d, want 100", summary.Calls)
	}
	if summary.MaxUS != 100000 {
		t.Fatalf("MaxUS = %d, want 100000", summary.MaxUS)
	}
	if summary.P50US < 49000 || summary.P50US > 51000 {
		t.Fatalf("P50US = %d, want about 50000", summary.P50US)
	}
	if summary.P95US < 90000 || summary.P95US > 100000 {
		t.Fatalf("P95US = %d, want about 95000", summary.P95US)
	}
	if want := int64(50500); summary.AvgUS < want-100 || summary.AvgUS > want+100 {
		t.Fatalf("AvgUS = %d, want about %d", summary.AvgUS, want)
	}
}

// TestPercentileDoesNotSnapToBucketBound verifies the interpolation: a median
// just above a bucket's lower bound must not be reported as that bucket's upper
// bound (2.05ms used to read as 5.0ms, which is what made the page hard to trust).
func TestPercentileDoesNotSnapToBucketBound(t *testing.T) {
	c := testCollector()

	for i := 0; i < 400; i++ {
		c.observeStage("waf_anomaly", 2050)
	}

	p50 := c.StageStat("waf_anomaly").summary("waf_anomaly").P50US
	if p50 < 2000 || p50 > 2300 {
		t.Fatalf("P50US = %d, want within one 250us bucket of 2050", p50)
	}
}

func TestPercentileTracksUniformDistribution(t *testing.T) {
	c := testCollector()

	// 1000 observations evenly spread from 500us to 4500us.
	for i := 0; i < 1000; i++ {
		c.observeStage("bot_detection", int64(500+4*i))
	}

	summary := c.StageStat("bot_detection").summary("bot_detection")
	// True median 2502us, true p95 4300us; a 250us bucket step keeps both close.
	if summary.P50US < 2400 || summary.P50US > 2600 {
		t.Fatalf("P50US = %d, want ~2500 (true median)", summary.P50US)
	}
	if summary.P95US < 4200 || summary.P95US > 4400 {
		t.Fatalf("P95US = %d, want ~4300 (true p95)", summary.P95US)
	}
}

func TestPercentileOfSingleObservationStaysInBucket(t *testing.T) {
	c := testCollector()
	c.observeStage("challenge", 2050)

	p50 := c.StageStat("challenge").summary("challenge").P50US
	if p50 < 2000 || p50 > 2250 {
		t.Fatalf("P50US = %d, want the 2ms-2.25ms bucket midpoint", p50)
	}
}

func TestWrapperMeasuresAndPassesThrough(t *testing.T) {
	c := testCollector()
	ctx := newTestContext()

	calls := 0
	inner := pipeline.HandlerFunc(func(got *pipeline.Context) error {
		calls++
		if got != ctx {
			t.Fatalf("wrapped handler received a different context")
		}
		time.Sleep(2 * time.Millisecond)
		return pipeline.ErrResponseWritten
	})

	wrapped := c.Wrap("waf_anomaly", inner)
	err := wrapped.Handle(ctx)

	if calls != 1 {
		t.Fatalf("inner handler calls = %d, want 1", calls)
	}
	if err != pipeline.ErrResponseWritten {
		t.Fatalf("error not passed through: %v", err)
	}

	timings := c.StageTimings(ctx)
	if len(timings) != 1 || timings[0].Stage != "waf_anomaly" {
		t.Fatalf("stage timings = %+v, want one entry for waf_anomaly", timings)
	}
	if timings[0].Micros < 1000 {
		t.Fatalf("recorded %dus, expected at least the 2ms sleep", timings[0].Micros)
	}
	if stat := c.StageStat("waf_anomaly").summary("waf_anomaly"); stat.Calls != 1 {
		t.Fatalf("stage aggregate calls = %d, want 1", stat.Calls)
	}
}

func TestWrapKeepsNilHandlerNil(t *testing.T) {
	c := testCollector()
	if got := c.Wrap("custom_rules", nil); got != nil {
		t.Fatalf("wrapping a nil handler produced %v, want nil", got)
	}
}

func TestTrackSamplesOnlySlowRequests(t *testing.T) {
	c := testCollector()
	c.SetSlowFloorUS(10000) // 10ms

	fast := &fakeExecutor{engineUS: 2000}
	slow := &fakeExecutor{engineUS: 25000}

	if err := c.Track(fast, newTestContext()); err != nil {
		t.Fatalf("Track(fast) error: %v", err)
	}
	slowCtx := newTestContext()
	c.recordStageTiming(slowCtx, "custom_rules", 9000)
	if err := c.Track(slow, slowCtx); err != nil {
		t.Fatalf("Track(slow) error: %v", err)
	}

	stats := c.EngineStats()
	if stats.Requests != 2 {
		t.Fatalf("Requests = %d, want 2", stats.Requests)
	}
	if stats.SlowRequests != 1 {
		t.Fatalf("SlowRequests = %d, want 1", stats.SlowRequests)
	}
	if len(stats.SlowSamples) != 1 {
		t.Fatalf("SlowSamples = %d, want 1", len(stats.SlowSamples))
	}

	sample := stats.SlowSamples[0]
	if sample.EngineUS != 25000 {
		t.Fatalf("sample engine = %d, want 25000", sample.EngineUS)
	}
	if sample.Host != "example.test" || sample.Path != "/api/items" {
		t.Fatalf("sample request identity = %q %q", sample.Host, sample.Path)
	}
	if len(sample.Stages) != 1 || sample.Stages[0].Stage != "custom_rules" {
		t.Fatalf("sample stages = %+v", sample.Stages)
	}
	if stats.MaxUS != 25000 {
		t.Fatalf("engine max = %d, want 25000", stats.MaxUS)
	}
}

func TestTrackIsNoOpWhenDisabled(t *testing.T) {
	c := New() // disabled by default
	exec := &fakeExecutor{engineUS: 50000}

	if err := c.Track(exec, newTestContext()); err != nil {
		t.Fatalf("Track error: %v", err)
	}
	if stats := c.EngineStats(); stats.Requests != 0 || len(stats.SlowSamples) != 0 {
		t.Fatalf("disabled collector recorded data: %+v", stats)
	}
}

func TestSampleRingKeepsNewestFirst(t *testing.T) {
	c := testCollector()
	c.SetSlowFloorUS(0)

	for i := 1; i <= defaultSampleCap+5; i++ {
		exec := &fakeExecutor{engineUS: int64(i) * 1000}
		if err := c.Track(exec, newTestContext()); err != nil {
			t.Fatalf("Track error: %v", err)
		}
	}

	samples := c.Samples()
	if len(samples) != defaultSampleCap {
		t.Fatalf("samples = %d, want %d", len(samples), defaultSampleCap)
	}
	if samples[0].EngineUS != int64(defaultSampleCap+5)*1000 {
		t.Fatalf("newest sample = %d, want %d", samples[0].EngineUS, (defaultSampleCap+5)*1000)
	}
	if samples[len(samples)-1].EngineUS != 6000 {
		t.Fatalf("oldest retained sample = %d, want 6000", samples[len(samples)-1].EngineUS)
	}
}

func TestEngineStatsSortedByP95(t *testing.T) {
	c := testCollector()
	for i := 0; i < 10; i++ {
		c.observeStage("cheap", 100)
		c.observeStage("expensive", 30000)
	}

	stats := c.EngineStats()
	if len(stats.Stages) != 2 {
		t.Fatalf("stages = %d, want 2", len(stats.Stages))
	}
	if stats.Stages[0].Stage != "expensive" {
		t.Fatalf("first stage = %q, want expensive", stats.Stages[0].Stage)
	}
}

func TestProcParsers(t *testing.T) {
	cpu, err := parseProcStat(strings.NewReader("cpu  100 20 30 400 40 10 0 0 0 0\ncpu0 1 2 3 4\n"))
	if err != nil {
		t.Fatalf("parseProcStat error: %v", err)
	}
	if cpu.total != 600 {
		t.Fatalf("total = %d, want 600", cpu.total)
	}
	if cpu.iowait != 40 {
		t.Fatalf("iowait = %d, want 40", cpu.iowait)
	}
	if cpu.busy != 160 {
		t.Fatalf("busy = %d, want 160", cpu.busy)
	}

	load, err := parseLoadavg(strings.NewReader("1.42 0.90 0.50 2/450 12345\n"))
	if err != nil {
		t.Fatalf("parseLoadavg error: %v", err)
	}
	if load != 1.42 {
		t.Fatalf("load = %v, want 1.42", load)
	}

	in, out, err := parseVmstat(strings.NewReader("pswpin 11\npswpout 22\npgpgin 1\n"))
	if err != nil {
		t.Fatalf("parseVmstat error: %v", err)
	}
	if in != 11 || out != 22 {
		t.Fatalf("swap in/out = %d/%d, want 11/22", in, out)
	}

	rss, err := parseStatm(strings.NewReader("20000 1234 500 1 0 300 0\n"))
	if err != nil {
		t.Fatalf("parseStatm error: %v", err)
	}
	if rss != 1234 {
		t.Fatalf("rss pages = %d, want 1234", rss)
	}
}

func TestHostSampleDeltas(t *testing.T) {
	base := time.Now().Add(-10 * time.Second)
	prev := procSnapshot{
		cpu:        cpuTimes{busy: 1000, iowait: 100, steal: 50, total: 1250},
		swapIn:     1000,
		swapOut:    2000,
		gcCount:    5,
		gcPause:    5_000_000,
		volCtxSw:   100,
		involCtxSw: 10,
		sampled:    true,
		sampledAt:  base,
		startedAt:  base.Add(-time.Minute),
	}

	now := base.Add(10 * time.Second)
	cpu := cpuTimes{busy: 1500, iowait: 150, steal: 100, total: 2350}
	gc := runtime.MemStats{NumGC: 7, PauseTotalNs: 9_000_000}

	sample := buildHostSample(now, prev, cpu, 1004, 2000, 100, 0.5, gc, 42, schedSnapshot{}, 150, 120, 15, 0, 0)

	if sample.CPUBusyPct < 43 || sample.CPUBusyPct > 48 {
		t.Fatalf("cpu busy = %.1f%%, want about 45.5", sample.CPUBusyPct)
	}
	if sample.IOWaitPct < 3 || sample.IOWaitPct > 6 {
		t.Fatalf("iowait = %.2f%%, want about 4.5", sample.IOWaitPct)
	}
	if sample.StealPct < 3 || sample.StealPct > 6 {
		t.Fatalf("steal = %.2f%%, want about 4.5", sample.StealPct)
	}
	if sample.SwapInPage != 4 {
		t.Fatalf("swap in delta = %d, want 4", sample.SwapInPage)
	}
	if sample.SwapOutPage != 0 {
		t.Fatalf("swap out delta = %d, want 0 (counter went backwards)", sample.SwapOutPage)
	}
	if sample.GCPauseMS < 1.9 || sample.GCPauseMS > 2.1 {
		t.Fatalf("gc pause = %.2fms, want about 2ms", sample.GCPauseMS)
	}
	if sample.Goroutines == 0 || sample.FDs != 42 {
		t.Fatalf("goroutines/fds = %d/%d", sample.Goroutines, sample.FDs)
	}
	if sample.UptimeS < 60 {
		t.Fatalf("uptime = %.1fs, want at least 60", sample.UptimeS)
	}
	if sample.VoluntaryCtxSw != 20 {
		t.Fatalf("vol_ctxsw delta = %d, want 20", sample.VoluntaryCtxSw)
	}
	if sample.InvoluntaryCtxSw != 5 {
		t.Fatalf("invol_ctxsw delta = %d, want 5", sample.InvoluntaryCtxSw)
	}
	// 150 jiffies over 10s = 1.5 CPU-seconds per 10s = 15% of one core.
	if sample.ProcessCPUPct < 14 || sample.ProcessCPUPct > 16 {
		t.Fatalf("process cpu = %.2f%%, want ~15%%", sample.ProcessCPUPct)
	}
}

func TestParseSelfCPUTicks(t *testing.T) {
	// /proc/self/stat shape: pid (comm) state ... utime stime ...
	line := "1234 (vibeswaf) S 1 2 3 4 5 6 7 8 9 10 4242 858 0 0 20 0 8 0 100 200 300\n"
	if got := parseSelfCPUTicks(strings.NewReader(line)); got != 5100 {
		t.Fatalf("ticks = %d, want 5100 (utime+stime)", got)
	}
	if got := parseSelfCPUTicks(strings.NewReader("garbage without parens\n")); got != 0 {
		t.Fatalf("ticks from garbage = %d, want 0", got)
	}
}

func TestProcessCPUAppearsInHostSample(t *testing.T) {
	c := testCollector()
	c.StartHostSampler(time.Hour)
	defer c.Stop()
	// Force a second sample so the delta has a previous reading to work with.
	c.sampleHost()

	latest, ok := c.LatestHostSample()
	if !ok {
		t.Fatal("no host sample recorded")
	}
	if latest.ProcessCPUPct < 0 {
		t.Fatalf("process cpu = %.2f, want >= 0", latest.ProcessCPUPct)
	}
}

func TestHostSamplerStoresSamples(t *testing.T) {
	c := testCollector()
	c.StartHostSampler(time.Hour) // one immediate sample, no ticker fire
	defer c.Stop()

	latest, ok := c.LatestHostSample()
	if !ok {
		t.Fatal("no host sample recorded")
	}
	if latest.TS.IsZero() {
		t.Fatal("host sample has no timestamp")
	}
	if latest.Goroutines <= 0 {
		t.Fatalf("goroutines = %d, want > 0", latest.Goroutines)
	}
	if samples := c.HostSamples(); len(samples) != 1 {
		t.Fatalf("host samples = %d, want 1", len(samples))
	}
}

func benchPipeline(b *testing.B, collect bool) {
	c := testCollector()
	c.SetEnabled(collect)
	c.SetSlowFloorUS(10000)

	inner := pipeline.HandlerFunc(func(*pipeline.Context) error { return nil })
	exec := &inlinePipeline{h: c.Wrap("custom_rules", inner)}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = c.Track(exec, newTestContext())
	}
}

func BenchmarkPipelineCollectDisabled(b *testing.B) { benchPipeline(b, false) }
func BenchmarkPipelineCollectEnabled(b *testing.B)  { benchPipeline(b, true) }

type inlinePipeline struct{ h pipeline.Handler }

func (p *inlinePipeline) Execute(ctx *pipeline.Context) error {
	ctx.PipelineDurationUS = 2000
	return p.h.Handle(ctx)
}

type fakeExecutor struct {
	engineUS int64
	err      error
}

func (f *fakeExecutor) Execute(ctx *pipeline.Context) error {
	ctx.PipelineDurationUS = f.engineUS
	return f.err
}
