package perf

import (
	"strings"
	"testing"

	"github.com/iodesk/VibesWAF/internal/pipeline"
)

// TestWrappedPipelineKeepsBehaviour proves the wrappers are transparent: the
// pipeline executes the same handlers, in the same order, and returns the same
// error it would without any measurement.
func TestWrappedPipelineKeepsBehaviour(t *testing.T) {
	c := testCollector()
	c.SetSlowFloorUS(0)

	var order []string
	first := pipeline.HandlerFunc(func(*pipeline.Context) error {
		order = append(order, "first")
		return nil
	})
	early := pipeline.HandlerFunc(func(ctx *pipeline.Context) error {
		order = append(order, "early")
		ctx.Action = "block"
		return pipeline.ErrResponseWritten
	})
	never := pipeline.HandlerFunc(func(*pipeline.Context) error {
		order = append(order, "never")
		return nil
	})

	p := pipeline.New(pipeline.PipelineConfig{
		Phase1: []pipeline.Handler{c.Wrap("first", first), c.Wrap("early", early)},
		Phase2: []pipeline.Handler{c.Wrap("never", never)},
		Phase3: c.Wrap("decision_engine", pipeline.HandlerFunc(func(*pipeline.Context) error { return nil })),
	})

	ctx := newTestContext()
	err := c.Track(p, ctx)

	if err != pipeline.ErrResponseWritten {
		t.Fatalf("Track returned %v, want ErrResponseWritten", err)
	}
	if got := strings.Join(order, ","); got != "first,early" {
		t.Fatalf("handler order = %q, want \"first,early\"", got)
	}
	if ctx.Action != "block" {
		t.Fatalf("ctx.Action = %q, want block", ctx.Action)
	}

	samples := c.Samples()
	if len(samples) != 1 {
		t.Fatalf("samples = %d, want 1", len(samples))
	}

	stages := samples[0].Stages
	if len(stages) != 2 {
		t.Fatalf("recorded stages = %d (%+v), want 2", len(stages), stages)
	}
	if stages[0].Stage != "first" || stages[1].Stage != "early" {
		t.Fatalf("stage names/order = %+v, want first then early", stages)
	}
	if samples[0].Action != "block" {
		t.Fatalf("sample action = %q, want block", samples[0].Action)
	}
}

// TestWrappedPipelineWithoutEarlyExit checks a full run keeps every stage.
func TestWrappedPipelineWithoutEarlyExit(t *testing.T) {
	c := testCollector()
	c.SetSlowFloorUS(0)

	names := []string{"challenge_validator", "ip_access_rule", "flood"}
	phase := make([]pipeline.Handler, 0, len(names))
	for _, name := range names {
		phase = append(phase, c.Wrap(name, pipeline.HandlerFunc(func(*pipeline.Context) error { return nil })))
	}

	p := pipeline.New(pipeline.PipelineConfig{
		Phase1: phase,
		Phase3: c.Wrap("decision_engine", pipeline.HandlerFunc(func(*pipeline.Context) error { return nil })),
	})
	ctx := newTestContext()

	if err := c.Track(p, ctx); err != nil {
		t.Fatalf("Track error: %v", err)
	}

	samples := c.Samples()
	if len(samples) != 1 {
		t.Fatalf("samples = %d, want 1", len(samples))
	}
	if len(samples[0].Stages) != len(names)+1 {
		t.Fatalf("stages = %+v, want %d entries", samples[0].Stages, len(names)+1)
	}
	for i, name := range names {
		if samples[0].Stages[i].Stage != name {
			t.Fatalf("stage %d = %q, want %q", i, samples[0].Stages[i].Stage, name)
		}
	}
	if last := samples[0].Stages[len(names)].Stage; last != "decision_engine" {
		t.Fatalf("last stage = %q, want decision_engine", last)
	}

	stats := c.EngineStats()
	if len(stats.Stages) != len(names)+1 {
		t.Fatalf("aggregated stages = %d, want %d", len(stats.Stages), len(names)+1)
	}
}

// TestBufferIsReusedAcrossRequests guards the pooled per-request buffer: a
// request must not inherit stages from the previous one.
func TestBufferIsReusedAcrossRequests(t *testing.T) {
	c := testCollector()
	c.SetSlowFloorUS(0)

	handler := c.Wrap("custom_rules", pipeline.HandlerFunc(func(*pipeline.Context) error { return nil }))
	exec := &inlinePipeline{h: handler}

	for i := 0; i < 5; i++ {
		if err := c.Track(exec, newTestContext()); err != nil {
			t.Fatalf("Track error: %v", err)
		}
	}

	for i, sample := range c.Samples() {
		if len(sample.Stages) != 1 {
			t.Fatalf("sample %d has %d stages (%+v), want exactly 1", i, len(sample.Stages), sample.Stages)
		}
	}
	if calls := c.StageStat("custom_rules").summary("custom_rules").Calls; calls != 5 {
		t.Fatalf("stage calls = %d, want 5", calls)
	}
}
