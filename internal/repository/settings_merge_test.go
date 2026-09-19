package repository

import (
	"testing"

	"github.com/iodesk/VibesWAF/internal/model"
)

const storedScoringConfigFixture = `{"trust": {"good_bot": -3, "stable_session": -3, "trusted_history": -2, "trusted_history_threshold": 10}, "weights": {"waf_anomaly": {"enabled": true, "max_score": 35, "multiplier": 1.5}, "bot_detection": {"enabled": true, "max_score": 40, "multiplier": 1}, "ip_reputation": {"enabled": true, "max_score": 35, "multiplier": 1}, "protocol_anomaly": {"enabled": true, "max_score": 35, "multiplier": 1}}, "thresholds": {"block": 65, "challenge": 33}}`

func TestMergeScoringConfigKeepsStoredValues(t *testing.T) {
	config, err := mergeScoringConfig([]byte(storedScoringConfigFixture))
	if err != nil {
		t.Fatalf("mergeScoringConfig returned %v", err)
	}

	if config.Thresholds.Block != 65 || config.Thresholds.Challenge != 33 {
		t.Fatalf("thresholds were overwritten: %+v", config.Thresholds)
	}
	if config.Weights.WAFAnomaly.MaxScore != 35 || config.Weights.WAFAnomaly.Multiplier != 1.5 {
		t.Fatalf("weights were overwritten: %+v", config.Weights.WAFAnomaly)
	}
	if config.Weights.BotDetection.MaxScore != 40 || config.Weights.IPReputation.MaxScore != 35 {
		t.Fatalf("weights were overwritten: %+v", config.Weights)
	}
	if config.Trust.TrustedHistory != -2 || config.Trust.TrustedHistoryThreshold != 10 {
		t.Fatalf("trust values were overwritten: %+v", config.Trust)
	}
	if config.Trust.GoodBot != -3 || config.Trust.StableSession != -3 {
		t.Fatalf("trust values were overwritten: %+v", config.Trust)
	}
}

func TestMergeScoringConfigFillsKeysMissingFromStoredConfig(t *testing.T) {
	defaults := model.DefaultScoringConfig()

	config, err := mergeScoringConfig([]byte(storedScoringConfigFixture))
	if err != nil {
		t.Fatalf("mergeScoringConfig returned %v", err)
	}

	if config.Trust.ViolationWAFThreshold != defaults.Trust.ViolationWAFThreshold {
		t.Fatalf("violation_waf_threshold = %d, want %d", config.Trust.ViolationWAFThreshold, defaults.Trust.ViolationWAFThreshold)
	}
	if config.Trust.ViolationIgnoreRuleIDs != defaults.Trust.ViolationIgnoreRuleIDs {
		t.Fatalf("violation_ignore_rule_ids = %q, want %q", config.Trust.ViolationIgnoreRuleIDs, defaults.Trust.ViolationIgnoreRuleIDs)
	}
	if config.Trust.TrustedHistoryTTLHours != defaults.Trust.TrustedHistoryTTLHours {
		t.Fatalf("trusted_history_ttl_hours = %d, want %d", config.Trust.TrustedHistoryTTLHours, defaults.Trust.TrustedHistoryTTLHours)
	}
	if config.Trust.ViolationResetTTLSeconds != defaults.Trust.ViolationResetTTLSeconds {
		t.Fatalf("violation_reset_ttl_seconds = %d, want %d", config.Trust.ViolationResetTTLSeconds, defaults.Trust.ViolationResetTTLSeconds)
	}
	if config.Thresholds.Block != 65 {
		t.Fatalf("merge must not fall back to the default block threshold, got %d", config.Thresholds.Block)
	}
}

func TestMergeScoringConfigRejectsInvalidJSON(t *testing.T) {
	if _, err := mergeScoringConfig([]byte("{")); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
}
