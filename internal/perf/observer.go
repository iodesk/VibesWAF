package perf

import (
	"time"

	"github.com/iodesk/VibesWAF/internal/pipeline"
)

// Executor is the only part of *pipeline.Pipeline this package needs.
type Executor interface {
	Execute(ctx *pipeline.Context) error
}

// stageTimingsKeySize is the initial capacity for a request's stage list. A
// pipeline runs at most this many wrapped stages, so one allocation covers the
// whole request.
const stageTimingsKeySize = 16

// Wrapper measures one pipeline handler without changing it. The wrapped
// handler is called exactly once with the same context, and its result —
// including any error — is returned unchanged.
type Wrapper struct {
	name string
	next pipeline.Handler
	c    *Collector
}

// Wrap returns a measuring wrapper around a handler. A nil handler stays nil,
// so wrapping never adds behaviour to a pipeline that did not have it.
func (c *Collector) Wrap(name string, h pipeline.Handler) pipeline.Handler {
	if h == nil {
		return nil
	}
	return &Wrapper{name: name, next: h, c: c}
}

// Handle times the wrapped handler and records the duration.
func (w *Wrapper) Handle(ctx *pipeline.Context) error {
	start := time.Now()
	err := w.next.Handle(ctx)
	micros := time.Since(start).Microseconds()

	w.c.observeStage(w.name, micros)
	w.c.recordStageTiming(ctx, w.name, micros)

	return err
}

// Name reports the stage name used in the measurements.
func (w *Wrapper) Name() string { return w.name }

func (c *Collector) recordStageTiming(ctx *pipeline.Context, name string, micros int64) {
	if ctx == nil || !c.enabled.Load() {
		return
	}

	var list []StageTiming
	if v, ok := ctx.GetExtra(stageTimingsKey); ok {
		list, _ = v.([]StageTiming)
	}
	if list == nil {
		list = make([]StageTiming, 0, stageTimingsKeySize)
	}

	list = append(list, StageTiming{Stage: name, Micros: micros})
	ctx.SetExtra(stageTimingsKey, list)
}

// StageTimings returns a copy of the stage durations recorded for a request.
func (c *Collector) StageTimings(ctx *pipeline.Context) []StageTiming {
	if ctx == nil {
		return nil
	}
	v, ok := ctx.GetExtra(stageTimingsKey)
	if !ok {
		return nil
	}
	list, ok := v.([]StageTiming)
	if !ok || len(list) == 0 {
		return nil
	}
	out := make([]StageTiming, len(list))
	copy(out, list)
	return out
}

// Track runs the pipeline and records how long it took. This is a measurement
// around the existing call site: the pipeline is executed exactly as before.
func (c *Collector) Track(p Executor, ctx *pipeline.Context) error {
	if p == nil {
		return nil
	}

	start := time.Now()
	err := p.Execute(ctx)
	total := time.Since(start)

	if ctx == nil {
		return err
	}

	engineUS := ctx.PipelineDurationUS
	if engineUS <= 0 {
		engineUS = total.Microseconds()
	}

	c.observeRequest(engineUS, total.Microseconds(), func() RequestSample {
		sample := RequestSample{
			TS:       time.Now(),
			Host:     requestHost(ctx),
			Method:   requestMethod(ctx),
			Path:     requestPath(ctx),
			Action:   ctx.Action,
			EngineUS: engineUS,
			TotalUS:  total.Microseconds(),
			Phase:    ctx.PhaseExit,
			Stages:   c.StageTimings(ctx),
		}
		sample.TrustedHistory = extractTHBreakdown(ctx)
		sample.StableSession = extractSSBreakdown(ctx)
		return sample
	})

	return err
}

// extractTHBreakdown reads trusted_history sub-timings from ctx.Extra.
func extractTHBreakdown(ctx *pipeline.Context) THBreakdown {
	return THBreakdown{
		ResetPhaseUS: extraInt64(ctx, "th_reset_us"),
		GetIntUS:     extraInt64(ctx, "th_getint_us"),
		LocalUS:      extraInt64(ctx, "th_local_us"),
	}
}

// extractSSBreakdown reads stable_session sub-timings from ctx.Extra.
func extractSSBreakdown(ctx *pipeline.Context) SSBreakdown {
	return SSBreakdown{
		GetUS:     extraInt64(ctx, "ss_get_us"),
		LocalUS:   extraInt64(ctx, "ss_local_us"),
		SetUS:     extraInt64(ctx, "ss_set_us"),
		SetReason: extraString(ctx, "ss_set_reason"),
	}
}

// extraInt64 reads an int64 stored by SetExtra, returning 0 when absent.
func extraInt64(ctx *pipeline.Context, key string) int64 {
	v, ok := ctx.GetExtra(key)
	if !ok {
		return 0
	}
	if n, ok := v.(int64); ok {
		return n
	}
	return 0
}

// extraString reads a string stored by SetExtra, returning "" when absent.
func extraString(ctx *pipeline.Context, key string) string {
	v, ok := ctx.GetExtra(key)
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func requestHost(ctx *pipeline.Context) string {
	if ctx.Request == nil {
		return ""
	}
	return ctx.Request.Host
}

func requestMethod(ctx *pipeline.Context) string {
	if ctx.Request == nil {
		return ""
	}
	return ctx.Request.Method
}

func requestPath(ctx *pipeline.Context) string {
	if ctx.Request == nil {
		return ""
	}
	if ctx.Request.URL == nil {
		return ""
	}
	return ctx.Request.URL.Path
}

// defaultCollector is the process-wide collector, mirroring the existing
// metrics package so call sites stay one-liners.
var defaultCollector = New()

func init() {
	defaultCollector.SetEnabled(true)
	defaultCollector.SetSlowFloorUS(defaultSlowFloorUS)
}

// Default returns the process-wide collector.
func Default() *Collector { return defaultCollector }

// Wrap wraps a handler with the process-wide collector.
func Wrap(stage string, h pipeline.Handler) pipeline.Handler {
	return defaultCollector.Wrap(stage, h)
}

// ObserveUpstream records one upstream (proxy) round-trip on the process-wide
// collector. Called from waf_handler after proxyToUpstream returns.
func ObserveUpstream(us int64) { defaultCollector.ObserveUpstream(us) }

// SnapshotEngine returns the engine aggregates of the process-wide collector.
func SnapshotEngine() EngineStats { return defaultCollector.EngineStats() }

// SnapshotHost returns the retained host samples of the process-wide collector.
func SnapshotHost() []HostSample { return defaultCollector.HostSamples() }

// LatestHostSample returns the newest host sample.
func LatestHostSample() (HostSample, bool) { return defaultCollector.LatestHostSample() }

// SetEnabled turns collection on or off.
func SetEnabled(on bool) { defaultCollector.SetEnabled(on) }

// SetSlowFloorUS sets the engine duration above which a request is sampled.
func SetSlowFloorUS(us int64) { defaultCollector.SetSlowFloorUS(us) }

// StartHostSampler starts the host sampler on the process-wide collector.
func StartHostSampler(d time.Duration) { defaultCollector.StartHostSampler(d) }

// Stop stops the host sampler on the process-wide collector.
func Stop() { defaultCollector.Stop() }

// Reset clears the process-wide collector.
func Reset() { defaultCollector.Reset() }

// Track executes the pipeline through the process-wide collector.
func Track(p Executor, ctx *pipeline.Context) error {
	return defaultCollector.Track(p, ctx)
}
