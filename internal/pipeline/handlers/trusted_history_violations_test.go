package handlers

import (
	"testing"

	"github.com/iodesk/VibesWAF/internal/model"
	"github.com/iodesk/VibesWAF/internal/pipeline"
	"github.com/iodesk/VibesWAF/internal/waf"
)

func violationContext() *pipeline.Context {
	return &pipeline.Context{RiskScore: pipeline.NewRiskScore()}
}

func violationScorer(trust model.TrustReductionConfig) *TrustedHistoryScorer {
	cfg := &model.ScoringConfig{Trust: trust}
	return newTrustedHistoryScorer(scoringConfigGetter(cfg), newTrustedHistoryRedisFake())
}

func defaultIgnoreTrust() model.TrustReductionConfig {
	return model.TrustReductionConfig{
		ViolationWAFThreshold:      2,
		ViolationProtocolThreshold: 2,
		ViolationHeaderThreshold:   4,
		ViolationIgnoreRuleIDs:     "920280",
		ViolationIgnoreCategories:  "protocol_enforcement",
	}
}

func TestRequestViolationsCountsNonIgnoredWAFRule(t *testing.T) {
	scorer := violationScorer(defaultIgnoreTrust())
	ctx := violationContext()
	ctx.SetExtra("waf_matched_rules", []waf.MatchedRuleInfo{{RuleID: 930130, Category: "lfi", Severity: 2}})

	violations := scorer.RequestViolations(ctx)

	if len(violations) != 1 {
		t.Fatalf("expected one violation, got %+v", violations)
	}
	if violations[0].Class != "waf" || violations[0].Detail != "930130" {
		t.Fatalf("violation = %+v", violations[0])
	}
}

func TestRequestViolationsSkipsIgnoredRuleIDAndCategory(t *testing.T) {
	scorer := violationScorer(defaultIgnoreTrust())
	ctx := violationContext()
	ctx.SetExtra("waf_matched_rules", []waf.MatchedRuleInfo{
		{RuleID: 920280, Category: "protocol_enforcement", Severity: 2},
		{RuleID: 999999, Category: "protocol_enforcement", Severity: 2},
	})

	if violations := scorer.RequestViolations(ctx); len(violations) != 0 {
		t.Fatalf("ignored rule id and category must not be reported, got %+v", violations)
	}
}

func TestRequestViolationsHonoursSeverityFloor(t *testing.T) {
	trust := defaultIgnoreTrust()
	trust.ViolationIgnoreSeverityBelow = 2
	scorer := violationScorer(trust)

	ctx := violationContext()
	ctx.SetExtra("waf_matched_rules", []waf.MatchedRuleInfo{{RuleID: 930130, Category: "lfi", Severity: 1}})
	if violations := scorer.RequestViolations(ctx); len(violations) != 0 {
		t.Fatalf("severity below the floor must be ignored, got %+v", violations)
	}

	ctx = violationContext()
	ctx.SetExtra("waf_matched_rules", []waf.MatchedRuleInfo{{RuleID: 930130, Category: "lfi", Severity: 2}})
	if violations := scorer.RequestViolations(ctx); len(violations) != 1 {
		t.Fatalf("severity at the floor must be counted, got %+v", violations)
	}
}

func TestRequestViolationsSeparatesEachClass(t *testing.T) {
	scorer := violationScorer(defaultIgnoreTrust())
	ctx := violationContext()
	ctx.SetExtra("waf_matched_rules", []waf.MatchedRuleInfo{{RuleID: 930130, Category: "lfi", Severity: 2}})
	ctx.RiskScore.Add(pipeline.ScoreCategoryProtocolAnomaly, "bad_protocol", 8)
	ctx.RiskScore.Add(pipeline.ScoreCategoryBotDetection, "missing_sec_fetch", 5)

	violations := scorer.RequestViolations(ctx)

	if len(violations) != 3 {
		t.Fatalf("expected three classes, got %+v", violations)
	}
	classes := []string{violations[0].Class, violations[1].Class, violations[2].Class}
	want := []string{"waf", "protocol", "header"}
	for i := range want {
		if classes[i] != want[i] {
			t.Fatalf("classes = %v, want %v", classes, want)
		}
	}
}

func TestRequestViolationsIgnoresBotSignalsAlone(t *testing.T) {
	scorer := violationScorer(defaultIgnoreTrust())
	ctx := violationContext()
	ctx.RiskScore.Add(pipeline.ScoreCategoryBotDetection, "missing_accept", 2)

	violations := scorer.RequestViolations(ctx)

	if len(violations) != 1 || violations[0].Class != "header" {
		t.Fatalf("bot signals must map to the header class only, got %+v", violations)
	}
}

func TestRequestViolationsCleanRequest(t *testing.T) {
	scorer := violationScorer(defaultIgnoreTrust())

	if violations := scorer.RequestViolations(violationContext()); len(violations) != 0 {
		t.Fatalf("clean request must report no violation, got %+v", violations)
	}
	if violations := scorer.RequestViolations(nil); len(violations) != 0 {
		t.Fatalf("nil context must report no violation, got %+v", violations)
	}
}
