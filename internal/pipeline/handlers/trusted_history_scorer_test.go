package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/iodesk/VibesWAF/internal/model"
	"github.com/iodesk/VibesWAF/internal/pipeline"
)

const (
	fakeHistoryKeyPrefix          = "th:"
	fakeHistoryCooldownKeyPrefix  = "th:cooldown:"
	fakeHistoryViolationKeyPrefix = "th:viol:"
	fakeHistoryResetKeyPrefix     = "th:reset:"
)

var errMissingKey = errors.New("redis: nil")

type trustedHistoryRedisFake struct {
	enabled bool

	counters map[string]int64
	values   map[string]string
	deleted  []string
	delCalls [][]string

	incremented bool
	counterKey  string
	cooldownKey string
	counterTTL  time.Duration
	cooldown    time.Duration
	lastSetTTL  time.Duration
}

func newTrustedHistoryRedisFake() *trustedHistoryRedisFake {
	return &trustedHistoryRedisFake{
		enabled:  true,
		counters: make(map[string]int64),
		values:   make(map[string]string),
	}
}

func (f *trustedHistoryRedisFake) IsEnabled() bool { return f.enabled }

func (f *trustedHistoryRedisFake) GetInt(_ context.Context, key string) (int64, error) {
	value, ok := f.counters[key]
	if !ok {
		return 0, errMissingKey
	}
	return value, nil
}

func (f *trustedHistoryRedisFake) Get(_ context.Context, key string) (string, error) {
	value, ok := f.values[key]
	if !ok || value == "" {
		return "", errMissingKey
	}
	return value, nil
}

func (f *trustedHistoryRedisFake) Set(_ context.Context, key string, value interface{}, ttl time.Duration) error {
	f.values[key] = fmt.Sprint(value)
	f.lastSetTTL = ttl
	return nil
}

func (f *trustedHistoryRedisFake) Del(_ context.Context, keys ...string) error {
	f.delCalls = append(f.delCalls, append([]string(nil), keys...))
	for _, key := range keys {
		f.deleted = append(f.deleted, key)
		delete(f.counters, key)
		delete(f.values, key)
	}
	return nil
}

func (f *trustedHistoryRedisFake) ResetHistoryWithCtx(_ context.Context, ip string) {
	key := fakeHistoryKeyPrefix + ip
	cooldownKey := fakeHistoryCooldownKeyPrefix + ip
	f.delCalls = append(f.delCalls, []string{key, cooldownKey})
	delete(f.counters, key)
	delete(f.counters, cooldownKey)
	delete(f.values, key)
	delete(f.values, cooldownKey)
	for _, class := range []string{"waf", "protocol", "header"} {
		violKey := fakeHistoryViolationKeyPrefix + class + ":" + ip
		violCooldownKey := violKey + ":cooldown"
		delete(f.counters, violKey)
		delete(f.counters, violCooldownKey)
		delete(f.values, violKey)
		delete(f.values, violCooldownKey)
	}
}

func (f *trustedHistoryRedisFake) IncrWithCooldown(_ context.Context, counterKey, cooldownKey string, counterTTL, cooldown time.Duration) (bool, error) {
	f.incremented = true
	f.counterKey = counterKey
	f.cooldownKey = cooldownKey
	f.counterTTL = counterTTL
	f.cooldown = cooldown
	f.counters[counterKey]++
	return true, nil
}

func (f *trustedHistoryRedisFake) GetResetAndCount(_ context.Context, resetKey, countKey string) (string, string, error) {
	if reason, ok := f.values[resetKey]; ok && reason != "" {
		delete(f.values, resetKey)
		return "reset", reason, nil
	}
	if v, ok := f.counters[countKey]; ok {
		return "ok", fmt.Sprintf("%d", v), nil
	}
	return "ok", "", nil
}

func scoringConfigGetter(cfg *model.ScoringConfig) func() *model.ScoringConfig {
	return func() *model.ScoringConfig { return cfg }
}

func TestResetHistoryDeletesCounterAndCooldownInOneCommand(t *testing.T) {
	redis := newTrustedHistoryRedisFake()
	redis.counters["th:1.2.3.4"] = 7
	redis.values["th:cooldown:1.2.3.4"] = "1"
	scorer := newTrustedHistoryScorer(nil, redis)

	scorer.ResetHistory("1.2.3.4")

	if len(redis.delCalls) != 1 {
		t.Fatalf("DEL calls = %d, want 1", len(redis.delCalls))
	}
	want := []string{"th:1.2.3.4", "th:cooldown:1.2.3.4"}
	if got := redis.delCalls[0]; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("DEL keys = %v, want %v", got, want)
	}
	if _, ok := redis.counters[want[0]]; ok {
		t.Fatal("history counter was not deleted")
	}
	if _, ok := redis.values[want[1]]; ok {
		t.Fatal("cooldown key was not deleted")
	}
}

func TestRecordCleanRequestUsesCooldown(t *testing.T) {
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(nil, redis)

	scorer.RecordCleanRequest("1.2.3.4")

	if !redis.incremented {
		t.Fatal("clean request counter was not incremented")
	}
	if redis.counterKey != "th:1.2.3.4" {
		t.Fatalf("counter key = %q", redis.counterKey)
	}
	if redis.cooldownKey != "th:cooldown:1.2.3.4" {
		t.Fatalf("cooldown key = %q", redis.cooldownKey)
	}
	if redis.counterTTL != trustedHistoryTTL {
		t.Fatalf("counter TTL = %v", redis.counterTTL)
	}
	if redis.cooldown != trustedHistoryCooldown {
		t.Fatalf("cooldown = %v", redis.cooldown)
	}
}

func TestRecordViolationResetsAfterThreshold(t *testing.T) {
	cfg := &model.ScoringConfig{Trust: model.TrustReductionConfig{ViolationWAFThreshold: 2, ViolationProtocolThreshold: 2, ViolationHeaderThreshold: 4}}
	redis := newTrustedHistoryRedisFake()
	redis.counters["th:1.2.3.4"] = 7
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	scorer.RecordViolation("1.2.3.4", "waf", "930130")

	if _, ok := redis.values["th:reset:1.2.3.4"]; ok {
		t.Fatal("first violation must not reset while the threshold is 2")
	}
	if redis.counters["th:viol:waf:1.2.3.4"] != 1 {
		t.Fatalf("waf violation counter = %d", redis.counters["th:viol:waf:1.2.3.4"])
	}

	scorer.RecordViolation("1.2.3.4", "waf", "930130")

	reason, ok := redis.values["th:reset:1.2.3.4"]
	if !ok {
		t.Fatal("reset marker missing after reaching the threshold")
	}
	if !strings.Contains(reason, "Violation detected, reset to zero") || !strings.Contains(reason, "930130") {
		t.Fatalf("reset reason = %q", reason)
	}
	if _, ok := redis.counters["th:1.2.3.4"]; ok {
		t.Fatal("clean streak counter must be cleared on reset")
	}
	if _, ok := redis.counters["th:viol:waf:1.2.3.4"]; !ok {
		t.Fatal("violation counter must be cleared on reset")
	}
}

func TestRecordViolationPerClassCountersAreIndependent(t *testing.T) {
	cfg := &model.ScoringConfig{Trust: model.TrustReductionConfig{ViolationWAFThreshold: 2, ViolationProtocolThreshold: 2, ViolationHeaderThreshold: 4}}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	scorer.RecordViolation("1.2.3.4", "protocol", "protocol_anomaly")

	if redis.counters["th:viol:protocol:1.2.3.4"] != 1 {
		t.Fatalf("protocol counter = %d", redis.counters["th:viol:protocol:1.2.3.4"])
	}
	if _, ok := redis.counters["th:viol:waf:1.2.3.4"]; ok {
		t.Fatal("waf counter must not be touched by a protocol violation")
	}
	if _, ok := redis.values["th:reset:1.2.3.4"]; ok {
		t.Fatal("one protocol violation must not reset with a threshold of 2")
	}
}

func TestRecordViolationDisabledClassIsIgnored(t *testing.T) {
	cfg := &model.ScoringConfig{}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	scorer.RecordViolation("1.2.3.4", "waf", "930130")

	if len(redis.counters) != 0 {
		t.Fatalf("class with threshold 0 must not be counted, counters=%v", redis.counters)
	}
	if _, ok := redis.values["th:reset:1.2.3.4"]; ok {
		t.Fatal("class with threshold 0 must never reset")
	}
}

func TestHandleShowsResetReasonOnce(t *testing.T) {
	cfg := &model.ScoringConfig{Trust: model.TrustReductionConfig{
		TrustedHistory:             -3,
		TrustedHistoryThreshold:    10,
		ViolationWAFThreshold:      2,
		ViolationProtocolThreshold: 2,
		ViolationHeaderThreshold:   4,
	}}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	scorer.RecordViolation("1.2.3.4", "waf", "930130")
	scorer.RecordViolation("1.2.3.4", "waf", "930130")

	ctx := &pipeline.Context{ClientIP: "1.2.3.4"}
	if err := scorer.Handle(ctx); err != nil {
		t.Fatalf("Handle returned %v", err)
	}
	if len(ctx.Trace.Stages) != 1 {
		t.Fatalf("expected one stage, got %d", len(ctx.Trace.Stages))
	}
	stage := ctx.Trace.Stages[0]
	if stage.Stage != "trusted_history" || stage.Result != "RESET" {
		t.Fatalf("stage = %s/%s", stage.Stage, stage.Result)
	}
	if !strings.Contains(stage.Reason, "Violation detected, reset to zero") || !strings.Contains(stage.Reason, "930130") {
		t.Fatalf("stage reason = %q", stage.Reason)
	}

	second := &pipeline.Context{ClientIP: "1.2.3.4"}
	if err := scorer.Handle(second); err != nil {
		t.Fatalf("Handle returned %v", err)
	}
	if len(second.Trace.Stages) != 1 || second.Trace.Stages[0].Result != "NEW" {
		t.Fatalf("reset reason must be consumed once, got %+v", second.Trace.Stages)
	}
}

func TestRecordCleanRequestUsesConfiguredTiming(t *testing.T) {
	cfg := &model.ScoringConfig{Trust: model.TrustReductionConfig{TrustedHistoryTTLHours: 48, TrustedHistoryCooldownMs: 5000}}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	scorer.RecordCleanRequest("1.2.3.4")

	if redis.counterTTL != 48*time.Hour {
		t.Fatalf("counter TTL = %v, want 48h", redis.counterTTL)
	}
	if redis.cooldown != 5*time.Second {
		t.Fatalf("cooldown = %v, want 5s", redis.cooldown)
	}
}

func TestRecordCleanRequestFallsBackToDefaults(t *testing.T) {
	cfg := &model.ScoringConfig{}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	scorer.RecordCleanRequest("1.2.3.4")

	if redis.counterTTL != trustedHistoryTTL {
		t.Fatalf("counter TTL = %v, want the built-in default %v", redis.counterTTL, trustedHistoryTTL)
	}
	if redis.cooldown != trustedHistoryCooldown {
		t.Fatalf("cooldown = %v, want the built-in default %v", redis.cooldown, trustedHistoryCooldown)
	}
}

func TestViolationTimingUsesConfigAndDefaults(t *testing.T) {
	configured := &model.ScoringConfig{Trust: model.TrustReductionConfig{
		ViolationWAFThreshold:    1,
		ViolationTTLHours:        72,
		ViolationResetTTLSeconds: 300,
		TrustedHistoryCooldownMs: 2000,
	}}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(configured), redis)

	scorer.RecordViolation("1.2.3.4", "waf", "930130")

	if redis.counterTTL != 72*time.Hour {
		t.Fatalf("violation counter TTL = %v, want 72h", redis.counterTTL)
	}
	if redis.cooldown != 2*time.Second {
		t.Fatalf("violation cooldown = %v, want 2s", redis.cooldown)
	}
	if redis.lastSetTTL != 5*time.Minute {
		t.Fatalf("reset marker TTL = %v, want 5m", redis.lastSetTTL)
	}

	fallbackRedis := newTrustedHistoryRedisFake()
	fallbackScorer := newTrustedHistoryScorer(scoringConfigGetter(&model.ScoringConfig{Trust: model.TrustReductionConfig{ViolationWAFThreshold: 1}}), fallbackRedis)

	fallbackScorer.RecordViolation("1.2.3.4", "waf", "930130")

	if fallbackRedis.counterTTL != trustedHistoryViolationTTL {
		t.Fatalf("violation counter TTL = %v, want the built-in default %v", fallbackRedis.counterTTL, trustedHistoryViolationTTL)
	}
	if fallbackRedis.lastSetTTL != trustedHistoryResetTTL {
		t.Fatalf("reset marker TTL = %v, want the built-in default %v", fallbackRedis.lastSetTTL, trustedHistoryResetTTL)
	}
}

func TestRecordViolationsWritesStagePerClass(t *testing.T) {
	cfg := &model.ScoringConfig{Trust: model.TrustReductionConfig{
		ViolationWAFThreshold:    2,
		ViolationHeaderThreshold: 1,
	}}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)
	ctx := &pipeline.Context{ClientIP: "1.2.3.4"}

	scorer.RecordViolations(ctx, []RequestViolation{
		{Class: "waf", Detail: "930130"},
		{Class: "header", Detail: "header_signals"},
	})

	if len(ctx.Trace.Stages) != 2 {
		t.Fatalf("expected a stage per class, got %+v", ctx.Trace.Stages)
	}

	waf := ctx.Trace.Stages[0]
	if waf.Stage != "trusted_history_violation" || waf.Result != "COUNTED" {
		t.Fatalf("waf stage = %s/%s", waf.Stage, waf.Result)
	}
	if waf.Reason != "waf 1/2" {
		t.Fatalf("waf reason = %q", waf.Reason)
	}

	header := ctx.Trace.Stages[1]
	if header.Result != "RESET" {
		t.Fatalf("header stage must report the reset, got %q", header.Result)
	}
	if header.Reason != "header 1/1" {
		t.Fatalf("header reason = %q", header.Reason)
	}
	evidence, ok := header.Evidence.(map[string]any)
	if !ok || evidence["class"] != "header" || evidence["threshold"] != 1 {
		t.Fatalf("header evidence = %+v", header.Evidence)
	}
}

func TestRecordViolationsKeepsCountingAcrossRequests(t *testing.T) {
	cfg := &model.ScoringConfig{Trust: model.TrustReductionConfig{ViolationHeaderThreshold: 4}}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)

	results := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		ctx := &pipeline.Context{ClientIP: "1.2.3.4"}
		scorer.RecordViolations(ctx, []RequestViolation{{Class: "header", Detail: "header_signals"}})
		results = append(results, ctx.Trace.Stages[0].Result+":"+ctx.Trace.Stages[0].Reason)
	}

	want := []string{"COUNTED:header 1/4", "COUNTED:header 2/4", "COUNTED:header 3/4", "RESET:header 4/4"}
	for i := range want {
		if results[i] != want[i] {
			t.Fatalf("step %d = %q, want %q (all: %v)", i, results[i], want[i], results)
		}
	}
}

func TestRecordViolationsSkipsDisabledClass(t *testing.T) {
	cfg := &model.ScoringConfig{}
	redis := newTrustedHistoryRedisFake()
	scorer := newTrustedHistoryScorer(scoringConfigGetter(cfg), redis)
	ctx := &pipeline.Context{ClientIP: "1.2.3.4"}

	scorer.RecordViolations(ctx, []RequestViolation{{Class: "waf", Detail: "930130"}})

	if ctx.Trace != nil && len(ctx.Trace.Stages) != 0 {
		t.Fatalf("disabled class must not add a stage, got %+v", ctx.Trace.Stages)
	}
}
