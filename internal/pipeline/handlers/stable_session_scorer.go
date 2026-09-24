package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/iodesk/VibesWAF/internal/cache"
	"github.com/iodesk/VibesWAF/internal/config"
	"github.com/iodesk/VibesWAF/internal/model"
	"github.com/iodesk/VibesWAF/internal/pipeline"
)

const stableSessionKeyPrefix = "ss:"
const stableSessionTTL = 4 * time.Hour
const stableSessionTimeout = 25 * time.Millisecond

const storedFieldCount = 4

type StableSessionEvidence struct {
	JA4Match  bool `json:"ja4_match"`
	JA4HMatch bool `json:"ja4h_match"`
	FPMatch   bool `json:"fp_match"`
	UAMatch   bool `json:"ua_match"`
	Reduction int  `json:"reduction"`
}

type StableSessionScorer struct {
	getConfig func() *model.ScoringConfig
	redis     *cache.RedisClient
	appCfg    *config.AppConfig
	l1        *stableSessionL1
}

func NewStableSessionScorer(getConfig func() *model.ScoringConfig, redis *cache.RedisClient) *StableSessionScorer {
	if getConfig == nil {
		getConfig = func() *model.ScoringConfig { return nil }
	}

	return &StableSessionScorer{
		getConfig: getConfig,
		redis:     redis,
		appCfg:    config.GetAppConfig(),
		l1:        newStableSessionL1(),
	}
}

func (h *StableSessionScorer) Handle(ctx *pipeline.Context) error {
	if ctx.HardDecision {
		return nil
	}

	cfg := h.getConfig()
	sessionTTL := stableSessionTimings(cfg)
	if cfg == nil {
		return nil
	}

	reduction := cfg.Trust.StableSession
	if reduction == 0 {
		return nil
	}

	if !h.redis.IsEnabled() {
		return nil
	}

	ja4 := ctx.GetExtraString("ja4")
	ja4hHeaderHash := ctx.GetExtraString("ja4h_header_hash")
	uaHash := computeUAHash(ctx.Normalized.UA)
	fingerprint := ctx.HTTPFingerprint

	if fingerprint == "" {
		return nil
	}

	ip := ctx.ClientIP
	key := stableSessionKeyPrefix + ip

	var stored string
	var getUS int64
	l1Hit := false

	if cached, ok := h.l1.get(ip); ok {
		stored = cached
		l1Hit = true
	} else {
		tGet := time.Now()
		redisCtx, redisCancel := context.WithTimeout(context.Background(), stableSessionTimeout)
		val, err := h.redis.Get(redisCtx, key)
		redisCancel()
		getUS = time.Since(tGet).Microseconds()

		if err != nil || val == "" {
			newValue := buildStoredValue(ja4, ja4hHeaderHash, fingerprint, uaHash)
			tSet := time.Now()
			redisCtx, redisCancel = context.WithTimeout(context.Background(), stableSessionTimeout)
			h.redis.Set(redisCtx, key, newValue, sessionTTL)
			redisCancel()
			setUS := time.Since(tSet).Microseconds()
			h.l1.set(ip, newValue)
			recordSSTimings(ctx, getUS, 0, setUS, "new")
			ctx.AddTrace(pipeline.StageTrace{
				Stage:  "stable_session",
				Result: "NEW",
				Reason: "Fingerprint recorded",
			})
			return nil
		}
		stored = val
		h.l1.set(ip, stored)
	}

	tLocal := time.Now()
	parts := strings.Split(stored, "|")

	var storedJA4, storedJA4H, storedFP, storedUA string
	if len(parts) >= storedFieldCount {
		storedJA4 = parts[0]
		storedJA4H = parts[1]
		storedFP = parts[2]
		storedUA = parts[3]
	} else {
		storedFP = stored
	}

	ja4Match := storedJA4 == ja4 && ja4 != ""
	ja4hMatch := storedJA4H == ja4hHeaderHash && ja4hHeaderHash != ""
	fpMatch := storedFP == fingerprint
	uaMatch := storedUA != "" && uaHash != "" && storedUA == uaHash

	if storedUA != "" {
		ctx.SetExtra("prev_ua_hash", storedUA)
	}
	ctx.SetExtra("ua_match", uaMatch)
	localUS := time.Since(tLocal).Microseconds()

	if ja4Match && fpMatch {
		if !l1Hit {
			newValue := buildStoredValue(ja4, ja4hHeaderHash, fingerprint, uaHash)
			tSet := time.Now()
			redisCtx, redisCancel := context.WithTimeout(context.Background(), stableSessionTimeout)
			h.redis.Set(redisCtx, key, newValue, sessionTTL)
			redisCancel()
			setUS := time.Since(tSet).Microseconds()
			h.l1.set(ip, newValue)
			recordSSTimings(ctx, getUS, localUS, setUS, "ttl_refresh")
		} else {
			recordSSTimings(ctx, getUS, localUS, 0, "l1_hit")
		}

		ctx.AddScore(pipeline.ScoreCategoryTrust, "stable_session", reduction)
		h.appCfg.LogDebug("[TRUST] Stable session: ip=%s reduction=%d", ip, reduction)

		evidence := StableSessionEvidence{
			JA4Match:  ja4Match,
			JA4HMatch: ja4hMatch,
			FPMatch:   fpMatch,
			UAMatch:   uaMatch,
			Reduction: reduction,
		}
		evidenceJSON, _ := json.Marshal(evidence)
		ctx.AddTrace(pipeline.StageTrace{
			Stage:    "stable_session",
			Score:    reduction,
			Reason:   "Stable session matched",
			Evidence: json.RawMessage(evidenceJSON),
		})
	} else {
		newValue := buildStoredValue(ja4, ja4hHeaderHash, fingerprint, uaHash)
		tSet := time.Now()
		redisCtx, redisCancel := context.WithTimeout(context.Background(), stableSessionTimeout)
		h.redis.Set(redisCtx, key, newValue, sessionTTL)
		redisCancel()
		setUS := time.Since(tSet).Microseconds()
		h.l1.set(ip, newValue)
		h.appCfg.LogDebug("[TRUST] Stable session mismatch: ip=%s", ip)
		recordSSTimings(ctx, getUS, localUS, setUS, "fp_changed")

		evidence := StableSessionEvidence{
			JA4Match:  ja4Match,
			JA4HMatch: ja4hMatch,
			FPMatch:   fpMatch,
			UAMatch:   uaMatch,
			Reduction: 0,
		}
		evidenceJSON, _ := json.Marshal(evidence)
		ctx.AddTrace(pipeline.StageTrace{
			Stage:    "stable_session",
			Result:   "CHANGED",
			Reason:   "Fingerprint changed",
			Evidence: json.RawMessage(evidenceJSON),
		})
	}

	return nil
}

// recordSSTimings stores per-op microseconds into ctx.Extra for the
// slow-request breakdown. setReason describes why the SET was performed.
func recordSSTimings(ctx *pipeline.Context, getUS, localUS, setUS int64, setReason string) {
	ctx.SetExtra("ss_get_us", getUS)
	ctx.SetExtra("ss_local_us", localUS)
	ctx.SetExtra("ss_set_us", setUS)
	ctx.SetExtra("ss_set_reason", setReason)
}

func buildStoredValue(ja4, ja4hHeaderHash, fingerprint, uaHash string) string {
	return ja4 + "|" + ja4hHeaderHash + "|" + fingerprint + "|" + uaHash
}

func computeUAHash(ua string) string {
	if ua == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(strings.ToLower(ua)))
	return hex.EncodeToString(hash[:])[:12]
}
