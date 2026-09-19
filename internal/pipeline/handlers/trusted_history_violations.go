package handlers

import (
	"strconv"
	"strings"

	"github.com/iodesk/VibesWAF/internal/model"
	"github.com/iodesk/VibesWAF/internal/pipeline"
	"github.com/iodesk/VibesWAF/internal/waf"
)

type RequestViolation struct {
	Class  string
	Detail string
}

func (h *TrustedHistoryScorer) RequestViolations(ctx *pipeline.Context) []RequestViolation {
	cfg := h.getConfig()
	if ctx == nil || cfg == nil {
		return nil
	}

	violations := make([]RequestViolation, 0, 3)

	if ids := nonIgnoredRuleIDs(ctx, cfg); len(ids) > 0 {
		violations = append(violations, RequestViolation{Class: "waf", Detail: strings.Join(ids, ",")})
	}
	if ctx.RiskScore != nil && ctx.RiskScore.ByCategory.ProtocolAnomaly > 0 {
		violations = append(violations, RequestViolation{Class: "protocol", Detail: "protocol_anomaly"})
	}
	if ctx.RiskScore != nil && ctx.RiskScore.ByCategory.BotDetection > 0 {
		violations = append(violations, RequestViolation{Class: "header", Detail: "header_signals"})
	}

	return violations
}

func nonIgnoredRuleIDs(ctx *pipeline.Context, cfg *model.ScoringConfig) []string {
	raw, ok := ctx.GetExtra("waf_matched_rules")
	if !ok {
		return nil
	}

	matched, ok := raw.([]waf.MatchedRuleInfo)
	if !ok || len(matched) == 0 {
		return nil
	}

	ignoreIDs := splitIgnoreList(cfg.Trust.ViolationIgnoreRuleIDs)
	ignoreCategories := splitIgnoreList(cfg.Trust.ViolationIgnoreCategories)
	severityFloor := cfg.Trust.ViolationIgnoreSeverityBelow

	ids := make([]string, 0, len(matched))
	for _, rule := range matched {
		if severityFloor > 0 && rule.Severity > 0 && rule.Severity < severityFloor {
			continue
		}
		if ignoreIDs[strconv.Itoa(rule.RuleID)] {
			continue
		}
		if ignoreCategories[strings.ToLower(rule.Category)] {
			continue
		}
		ids = append(ids, strconv.Itoa(rule.RuleID))
	}

	return ids
}

func splitIgnoreList(csv string) map[string]bool {
	entries := make(map[string]bool)
	for _, part := range strings.Split(csv, ",") {
		value := strings.ToLower(strings.TrimSpace(part))
		if value != "" {
			entries[value] = true
		}
	}
	return entries
}

func violationThreshold(cfg *model.ScoringConfig, class string) int {
	switch class {
	case "waf":
		return cfg.Trust.ViolationWAFThreshold
	case "protocol":
		return cfg.Trust.ViolationProtocolThreshold
	case "header":
		return cfg.Trust.ViolationHeaderThreshold
	default:
		return 0
	}
}
