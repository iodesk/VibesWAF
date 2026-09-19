package handlers

import (
	"time"

	"github.com/iodesk/VibesWAF/internal/model"
)

// durationOr converts a configured value into a duration and falls back to the
// built-in default when the value is unset, so a zero duration never reaches Redis.
func durationOr(value int, unit, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return time.Duration(value) * unit
}

// trustedHistoryTimings returns the streak TTL and the per-IP tick cooldown.
func trustedHistoryTimings(cfg *model.ScoringConfig) (time.Duration, time.Duration) {
	ttl := trustedHistoryTTL
	cooldown := trustedHistoryCooldown
	if cfg != nil {
		ttl = durationOr(cfg.Trust.TrustedHistoryTTLHours, time.Hour, trustedHistoryTTL)
		cooldown = durationOr(cfg.Trust.TrustedHistoryCooldownMs, time.Millisecond, trustedHistoryCooldown)
	}
	return ttl, cooldown
}

// violationTimings returns the violation counter TTL and the reset marker TTL.
func violationTimings(cfg *model.ScoringConfig, cooldown time.Duration) (time.Duration, time.Duration) {
	violationTTL := trustedHistoryViolationTTL
	resetTTL := trustedHistoryResetTTL
	if cfg != nil {
		violationTTL = durationOr(cfg.Trust.ViolationTTLHours, time.Hour, trustedHistoryViolationTTL)
		resetTTL = durationOr(cfg.Trust.ViolationResetTTLSeconds, time.Second, trustedHistoryResetTTL)
	}
	return violationTTL, resetTTL
}

// stableSessionTimings returns the stable session TTL.
func stableSessionTimings(cfg *model.ScoringConfig) time.Duration {
	if cfg == nil {
		return stableSessionTTL
	}
	return durationOr(cfg.Trust.StableSessionTTLHours, time.Hour, stableSessionTTL)
}
