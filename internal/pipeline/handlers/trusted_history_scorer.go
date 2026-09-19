package handlers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/iodesk/VibesWAF/internal/cache"
	"github.com/iodesk/VibesWAF/internal/config"
	"github.com/iodesk/VibesWAF/internal/model"
	"github.com/iodesk/VibesWAF/internal/pipeline"
)

const trustedHistoryKeyPrefix = "th:"
const trustedHistoryCooldownKeyPrefix = "th:cooldown:"
const trustedHistoryViolationKeyPrefix = "th:viol:"
const trustedHistoryResetKeyPrefix = "th:reset:"
const trustedHistoryTTL = 24 * time.Hour
const trustedHistoryCooldown = time.Second
const trustedHistoryViolationTTL = 24 * time.Hour
const trustedHistoryResetTTL = time.Minute

var trustedHistoryViolationClasses = []string{"waf", "protocol", "header"}

type trustedHistoryRedis interface {
	IsEnabled() bool
	GetInt(context.Context, string) (int64, error)
	Get(context.Context, string) (string, error)
	Set(context.Context, string, interface{}, time.Duration) error
	Del(context.Context, string) error
	IncrWithCooldown(context.Context, string, string, time.Duration, time.Duration) (bool, error)
}

type TrustedHistoryScorer struct {
	getConfig func() *model.ScoringConfig
	redis     trustedHistoryRedis
	appCfg    *config.AppConfig
}

func NewTrustedHistoryScorer(getConfig func() *model.ScoringConfig, redis *cache.RedisClient) *TrustedHistoryScorer {
	return newTrustedHistoryScorer(getConfig, redis)
}

func newTrustedHistoryScorer(getConfig func() *model.ScoringConfig, redis trustedHistoryRedis) *TrustedHistoryScorer {
	if getConfig == nil {
		getConfig = func() *model.ScoringConfig { return nil }
	}

	return &TrustedHistoryScorer{
		getConfig: getConfig,
		redis:     redis,
		appCfg:    config.GetAppConfig(),
	}
}

func (h *TrustedHistoryScorer) Handle(ctx *pipeline.Context) error {
	if ctx.HardDecision {
		return nil
	}

	cfg := h.getConfig()
	if cfg == nil {
		return nil
	}

	threshold := cfg.Trust.TrustedHistoryThreshold
	reduction := cfg.Trust.TrustedHistory
	if threshold <= 0 || reduction == 0 {
		return nil
	}

	if !h.redis.IsEnabled() {
		return nil
	}

	if reason, ok := h.consumeResetReason(ctx.ClientIP); ok {
		ctx.AddTrace(pipeline.StageTrace{
			Stage:  "trusted_history",
			Result: "RESET",
			Reason: reason,
		})
		return nil
	}

	violations := h.RequestViolations(ctx)

	key := trustedHistoryKeyPrefix + ctx.ClientIP
	count, err := h.redis.GetInt(context.Background(), key)
	if err != nil {
		// No history yet for this IP
		result, reason := "NEW", "No history yet"
		if len(violations) > 0 {
			result = "VIOLATION"
			reason = "No clean history yet (violation on this request: " + violationClasses(violations) + ")"
		}
		ctx.AddTrace(pipeline.StageTrace{
			Stage:  "trusted_history",
			Result: result,
			Reason: reason,
		})
		return nil
	}

	if count >= int64(threshold) {
		ctx.AddScore(pipeline.ScoreCategoryTrust, "trusted_history", reduction)
		h.appCfg.LogDebug("[TRUST] Trusted history: ip=%s count=%d threshold=%d reduction=%d", ctx.ClientIP, count, threshold, reduction)
		reason := fmt.Sprintf("%d clean requests (threshold: %d)", count, threshold)
		if len(violations) > 0 {
			reason += " - violation on this request: " + violationClasses(violations)
		}
		ctx.AddTrace(pipeline.StageTrace{
			Stage:  "trusted_history",
			Score:  reduction,
			Reason: reason,
		})
	} else {
		result, reason := "PENDING", fmt.Sprintf("%d / %d clean requests", count, threshold)
		if len(violations) > 0 {
			result = "VIOLATION"
			reason = fmt.Sprintf("%d / %d clean requests - not counted (violation: %s)", count, threshold, violationClasses(violations))
		}
		ctx.AddTrace(pipeline.StageTrace{
			Stage:  "trusted_history",
			Result: result,
			Reason: reason,
		})
	}

	return nil
}

// RecordCleanRequest increments the clean request counter for an IP.
// Called by waf_handler after action=allow.
func (h *TrustedHistoryScorer) RecordCleanRequest(ip string) {
	if !h.redis.IsEnabled() {
		return
	}
	ttl, cooldown := trustedHistoryTimings(h.getConfig())
	key := trustedHistoryKeyPrefix + ip
	cooldownKey := trustedHistoryCooldownKeyPrefix + ip
	_, _ = h.redis.IncrWithCooldown(context.Background(), key, cooldownKey, ttl, cooldown)
}

type ViolationCount struct {
	Class     string
	Count     int
	Threshold int
	Tripped   bool
}

// RecordViolation counts a violation of one class for an IP and resets the clean
// streak once the class threshold from the scoring config is reached.
func (h *TrustedHistoryScorer) RecordViolation(ip, class, detail string) {
	h.recordViolation(ip, class, detail)
}

// RecordViolations counts every violated class of a request and writes one trace
// stage per class, so a violating request never reads like a clean one.
func (h *TrustedHistoryScorer) RecordViolations(ctx *pipeline.Context, violations []RequestViolation) {
	if ctx == nil {
		return
	}

	for _, violation := range violations {
		count := h.recordViolation(ctx.ClientIP, violation.Class, violation.Detail)
		if count.Threshold <= 0 {
			continue
		}

		result := "COUNTED"
		if count.Tripped {
			result = "RESET"
		}

		ctx.AddTrace(pipeline.StageTrace{
			Stage:  "trusted_history_violation",
			Result: result,
			Reason: fmt.Sprintf("%s %d/%d", count.Class, count.Count, count.Threshold),
			Evidence: map[string]any{
				"class":     count.Class,
				"count":     count.Count,
				"threshold": count.Threshold,
				"detail":    violation.Detail,
			},
		})
	}
}

func (h *TrustedHistoryScorer) recordViolation(ip, class, detail string) ViolationCount {
	outcome := ViolationCount{Class: class}

	if !h.redis.IsEnabled() {
		return outcome
	}

	cfg := h.getConfig()
	if cfg == nil {
		return outcome
	}

	threshold := violationThreshold(cfg, class)
	outcome.Threshold = threshold
	if threshold <= 0 {
		return outcome
	}

	_, cooldown := trustedHistoryTimings(cfg)
	violationTTL, _ := violationTimings(cfg, cooldown)
	key := trustedHistoryViolationKeyPrefix + class + ":" + ip
	cooldownKey := key + ":cooldown"
	_, _ = h.redis.IncrWithCooldown(context.Background(), key, cooldownKey, violationTTL, cooldown)

	count, err := h.redis.GetInt(context.Background(), key)
	if err != nil {
		return outcome
	}

	outcome.Count = int(count)
	if count < int64(threshold) {
		return outcome
	}

	outcome.Tripped = true
	h.resetWithReason(ip, fmt.Sprintf("Violation detected, reset to zero (%s %s)", class, detail))
	return outcome
}

func violationClasses(violations []RequestViolation) string {
	classes := make([]string, 0, len(violations))
	for _, violation := range violations {
		classes = append(classes, violation.Class)
	}
	return strings.Join(classes, ",")
}

func (h *TrustedHistoryScorer) resetWithReason(ip, reason string) {
	ctx := context.Background()

	h.ResetHistory(ip)

	for _, class := range trustedHistoryViolationClasses {
		key := trustedHistoryViolationKeyPrefix + class + ":" + ip
		_ = h.redis.Del(ctx, key)
		_ = h.redis.Del(ctx, key+":cooldown")
	}

	_, resetTTL := violationTimings(h.getConfig(), trustedHistoryCooldown)
	_ = h.redis.Set(ctx, trustedHistoryResetKeyPrefix+ip, reason, resetTTL)
}

func (h *TrustedHistoryScorer) consumeResetReason(ip string) (string, bool) {
	if !h.redis.IsEnabled() {
		return "", false
	}

	ctx := context.Background()
	key := trustedHistoryResetKeyPrefix + ip

	reason, err := h.redis.Get(ctx, key)
	if err != nil || reason == "" {
		return "", false
	}

	_ = h.redis.Del(ctx, key)
	return reason, true
}

// ResetHistory resets the trusted history counter for an IP.
// Called when an IP gets blocked or challenged.
func (h *TrustedHistoryScorer) ResetHistory(ip string) {
	if !h.redis.IsEnabled() {
		return
	}
	key := trustedHistoryKeyPrefix + ip
	cooldownKey := trustedHistoryCooldownKeyPrefix + ip
	ctx := context.Background()
	_ = h.redis.Del(ctx, key)
	_ = h.redis.Del(ctx, cooldownKey)
}
