package handlers

import (
	"testing"

	"github.com/iodesk/VibesWAF/internal/pipeline"
)

func TestCacheCheckSkipsAfterHardDecisionWithoutCacheAccess(t *testing.T) {
	handler := NewCacheCheckHandler(nil)
	ctx := &pipeline.Context{HardDecision: true}

	if err := handler.Handle(ctx); err != nil {
		t.Fatalf("Handle returned %v", err)
	}
	if len(ctx.Trace.Stages) != 1 {
		t.Fatalf("trace stages = %d, want 1", len(ctx.Trace.Stages))
	}
	stage := ctx.Trace.Stages[0]
	if stage.Stage != "decision_cache" || stage.Result != "SKIP" || stage.Reason != "hard_decision" {
		t.Fatalf("stage = %+v, want decision_cache SKIP hard_decision", stage)
	}
}

func TestRulesEngineSkipsAfterHardDecisionWithoutRuleAccess(t *testing.T) {
	handler := NewRulesEngineHandler(nil, nil)
	ctx := &pipeline.Context{HardDecision: true}

	if err := handler.Handle(ctx); err != nil {
		t.Fatalf("Handle returned %v", err)
	}
	if len(ctx.Trace.Stages) != 1 {
		t.Fatalf("trace stages = %d, want 1", len(ctx.Trace.Stages))
	}
	stage := ctx.Trace.Stages[0]
	if stage.Stage != "custom_rules" || stage.Result != "SKIP" || stage.Reason != "hard_decision" {
		t.Fatalf("stage = %+v, want custom_rules SKIP hard_decision", stage)
	}
}
