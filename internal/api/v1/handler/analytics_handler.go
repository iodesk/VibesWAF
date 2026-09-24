package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/iodesk/VibesWAF/internal/config"
	"github.com/iodesk/VibesWAF/internal/logger"
)

type AnalyticsHandler struct {
	logger        *logger.Clickhouse
	trafficCache  *analyticsCache[TrafficAnalyticsResponse]
	threatsCache  *analyticsCache[[]ThreatEntry]
	insightsCache *analyticsCache[DashboardInsightsResponse]
	wafStatsCache *analyticsCache[WAFStatsResponse]
}

// dashboardCacheTTL covers the dashboard's 60s polling interval with margin, so
// a poll is usually served from cache instead of re-reading millions of rows
// from ClickHouse inside the WAF process.
const dashboardCacheTTL = 90 * time.Second

func NewAnalyticsHandler(logger *logger.Clickhouse) *AnalyticsHandler {
	return &AnalyticsHandler{
		logger:        logger,
		trafficCache:  newAnalyticsCache[TrafficAnalyticsResponse](dashboardCacheTTL),
		threatsCache:  newAnalyticsCache[[]ThreatEntry](dashboardCacheTTL),
		insightsCache: newAnalyticsCache[DashboardInsightsResponse](dashboardCacheTTL),
		wafStatsCache: newAnalyticsCache[WAFStatsResponse](dashboardCacheTTL),
	}
}

// validRanges defines all accepted range values for threat intel endpoints.
var validRanges = map[string]bool{
	"5min": true, "15min": true, "1h": true,
	"1d": true, "7d": true, "30d": true,
}

// rangeToWhereClause returns a ClickHouse WHERE time condition and a label format.
// Returns (whereExpr, labelFormat, bucketExpr, bucketCount, isMinute)
func rangeToWhereClause(rangeParam string) (where, labelFmt, bucketFn string, bucketCount int) {
	switch rangeParam {
	case "5min":
		return "ts >= now() - interval 5 minute", "15:04", "toStartOfMinute(ts)", 5
	case "15min":
		return "ts >= now() - interval 15 minute", "15:04", "toStartOfMinute(ts)", 15
	case "1h":
		return "ts >= now() - interval 1 hour", "15:04", "toStartOfMinute(ts)", 60
	case "1d":
		return "ts >= now() - interval 1 day", "15:04", "toStartOfHour(ts)", 24
	case "7d":
		return "ts >= now() - interval 7 day", "Jan 2", "toDate(ts)", 7
	case "30d":
		return "ts >= now() - interval 30 day", "Jan 2", "toDate(ts)", 30
	default:
		return "ts >= now() - interval 7 day", "Jan 2", "toDate(ts)", 7
	}
}

func validateRange(rangeParam string) bool {
	return validRanges[rangeParam]
}

// sanitizeAppID strips any character that isn't alphanumeric, dash, or underscore.
// App IDs are user-defined slugs — this prevents SQL injection via string interpolation.
func sanitizeAppID(id string) string {
	out := make([]byte, 0, len(id))
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			out = append(out, c)
		}
	}
	return string(out)
}

func formatLabelForRange(t time.Time, rangeParam string) string {
	switch rangeParam {
	case "5min", "15min", "1h", "1d":
		return t.Format("15:04")
	default:
		monthNames := []string{"", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
		return monthNames[t.Month()] + " " + t.Format("2")
	}
}

type TrafficDataPoint struct {
	Timestamp string `json:"timestamp"`
	Label     string `json:"label"`
	Allow     uint64 `json:"allow"`
	Block     uint64 `json:"block"`
	Challenge uint64 `json:"challenge"`
}

type TrafficAnalyticsResponse struct {
	Range   string             `json:"range"`
	Data    []TrafficDataPoint `json:"data"`
	Summary struct {
		Total     uint64 `json:"total"`
		Allow     uint64 `json:"allow"`
		Block     uint64 `json:"block"`
		BlockWAF  uint64 `json:"block_waf"`
		BlockBot  uint64 `json:"block_bot"`
		Challenge uint64 `json:"challenge"`
	} `json:"summary"`
}

type CacheHistoryPoint struct {
	Label     string  `json:"label"`
	CacheHit  uint64  `json:"cache_hit"`
	CacheMiss uint64  `json:"cache_miss"`
	HitRate   float64 `json:"hit_rate"`
}

type CacheAnalyticsResponse struct {
	Range   string              `json:"range"`
	Data    []CacheHistoryPoint `json:"data"`
	Summary struct {
		TotalHit  uint64  `json:"total_hit"`
		TotalMiss uint64  `json:"total_miss"`
		HitRate   float64 `json:"hit_rate"`
	} `json:"summary"`
}

func (h *AnalyticsHandler) GetCacheAnalytics(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if rangeParam != "1d" && rangeParam != "7d" && rangeParam != "30d" {
		respondError(w, http.StatusBadRequest, "Invalid range. Must be 1d, 7d, or 30d")
		return
	}

	var query, timeFormat string
	var days int

	switch rangeParam {
	case "1d":
		days, timeFormat = 1, "2006-01-02T15:00:00Z"
		query = `SELECT toStartOfHour(ts) as t, countIf(cache_hit=true), countIf(cache_hit=false)
			FROM waf_events WHERE ts >= now()-toIntervalDay(1) AND action IN ('block','challenge')
			GROUP BY t ORDER BY t ASC`
	case "7d":
		days, timeFormat = 7, "2006-01-02"
		query = `SELECT toDate(ts) as t, countIf(cache_hit=true), countIf(cache_hit=false)
			FROM waf_events WHERE ts >= now()-toIntervalDay(7) AND action IN ('block','challenge')
			GROUP BY t ORDER BY t ASC`
	case "30d":
		days, timeFormat = 30, "2006-01-02"
		query = `SELECT toDate(ts) as t, countIf(cache_hit=true), countIf(cache_hit=false)
			FROM waf_events WHERE ts >= now()-toIntervalDay(30) AND action IN ('block','challenge')
			GROUP BY t ORDER BY t ASC`
	}

	rows, err := h.logger.Conn().Query(context.Background(), query)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query cache analytics: "+err.Error())
		return
	}
	defer rows.Close()

	dataMap := make(map[string]*CacheHistoryPoint)
	var totalHit, totalMiss uint64

	for rows.Next() {
		var bucket time.Time
		var hits, misses uint64
		if err := rows.Scan(&bucket, &hits, &misses); err != nil {
			continue
		}
		key := bucket.Format(timeFormat)
		total := hits + misses
		var rate float64
		if total > 0 {
			rate = float64(hits) / float64(total) * 100
		}
		dataMap[key] = &CacheHistoryPoint{
			Label:     formatLabel(bucket, rangeParam),
			CacheHit:  hits,
			CacheMiss: misses,
			HitRate:   rate,
		}
		totalHit += hits
		totalMiss += misses
	}

	data := generateCacheTimeBuckets(rangeParam, days, dataMap, timeFormat)

	var summaryRate float64
	if totalHit+totalMiss > 0 {
		summaryRate = float64(totalHit) / float64(totalHit+totalMiss) * 100
	}

	resp := CacheAnalyticsResponse{Range: rangeParam, Data: data}
	resp.Summary.TotalHit = totalHit
	resp.Summary.TotalMiss = totalMiss
	resp.Summary.HitRate = summaryRate
	respondJSON(w, http.StatusOK, resp)
}

func generateCacheTimeBuckets(rangeParam string, days int, dataMap map[string]*CacheHistoryPoint, timeFormat string) []CacheHistoryPoint {
	var data []CacheHistoryPoint
	now := time.Now()

	if rangeParam == "1d" {
		for i := 23; i >= 0; i-- {
			t := now.Add(-time.Duration(i) * time.Hour)
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
			if p, ok := dataMap[t.Format(timeFormat)]; ok {
				data = append(data, *p)
			} else {
				data = append(data, CacheHistoryPoint{Label: formatLabel(t, rangeParam)})
			}
		}
	} else {
		for i := days - 1; i >= 0; i-- {
			t := now.AddDate(0, 0, -i)
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
			if p, ok := dataMap[t.Format(timeFormat)]; ok {
				data = append(data, *p)
			} else {
				data = append(data, CacheHistoryPoint{Label: formatLabel(t, rangeParam)})
			}
		}
	}
	return data
}

func (h *AnalyticsHandler) GetTrafficAnalytics(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}
	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if rangeParam != "1d" && rangeParam != "7d" && rangeParam != "30d" {
		respondError(w, http.StatusBadRequest, "Invalid range. Must be 1d, 7d, or 30d")
		return
	}
	appID := r.URL.Query().Get("app_id")
	defer startAnalyticsEndpointTrace("dashboard.traffic", rangeParam, appID, config.GetAppConfig().LogInfo)()
	response, err := h.trafficCache.getNamed(r.Context(), "dashboard.traffic", rangeParam+":"+appID, func(ctx context.Context) (TrafficAnalyticsResponse, error) {
		return h.loadTrafficAnalytics(ctx, rangeParam, appID)
	})
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to query analytics")
		return
	}
	respondJSON(w, http.StatusOK, response)
}

func (h *AnalyticsHandler) loadTrafficAnalytics(ctx context.Context, rangeParam, appID string) (TrafficAnalyticsResponse, error) {
	var query, timeFormat string
	var days int

	switch rangeParam {
	case "1d":
		days, timeFormat = 1, "2006-01-02T15:00:00Z"
		query = `SELECT toStartOfHour(ts) as time_bucket,
				countIf(action='allow'), countIf(action='block'),
				countIf(action='block' AND reason LIKE 'owasp_crs_rule:%'),
				countIf(action='block' AND reason LIKE 'bot_score:%'),
				countIf(action='challenge')
			FROM waf_events WHERE ts >= now()-toIntervalDay(1)`
	case "7d":
		days, timeFormat = 7, "2006-01-02"
		query = `SELECT toDate(ts) as time_bucket,
				countIf(action='allow'), countIf(action='block'),
				countIf(action='block' AND reason LIKE 'owasp_crs_rule:%'),
				countIf(action='block' AND reason LIKE 'bot_score:%'),
				countIf(action='challenge')
			FROM waf_events WHERE ts >= now()-toIntervalDay(7)`
	case "30d":
		days, timeFormat = 30, "2006-01-02"
		query = `SELECT toDate(ts) as time_bucket,
				countIf(action='allow'), countIf(action='block'),
				countIf(action='block' AND reason LIKE 'owasp_crs_rule:%'),
				countIf(action='block' AND reason LIKE 'bot_score:%'),
				countIf(action='challenge')
			FROM waf_events WHERE ts >= now()-toIntervalDay(30)`
	}

	args := []interface{}{}
	if appID != "" {
		query += " AND app_id = ?"
		args = append(args, appID)
	}
	query += " GROUP BY time_bucket ORDER BY time_bucket ASC"

	trace := newAnalyticsQueryTrace("dashboard.traffic", "traffic_buckets", rangeParam, appID, config.GetAppConfig().LogInfo)
	rows, err := h.logger.Conn().Query(trace.context(ctx), query, args...)
	if err != nil {
		trace.finish(err)
		return TrafficAnalyticsResponse{}, err
	}
	defer rows.Close()

	dataMap := make(map[string]*TrafficDataPoint)
	var totalAllow, totalBlock, totalBlockWAF, totalBlockBot, totalChallenge uint64

	for rows.Next() {
		var bucket time.Time
		var allow, block, blockWAF, blockBot, challenge uint64
		if err := rows.Scan(&bucket, &allow, &block, &blockWAF, &blockBot, &challenge); err != nil {
			trace.finish(err)
			return TrafficAnalyticsResponse{}, err
		}
		key := bucket.Format(timeFormat)
		dataMap[key] = &TrafficDataPoint{
			Timestamp: bucket.Format(time.RFC3339),
			Label:     formatLabel(bucket, rangeParam),
			Allow:     allow,
			Block:     block,
			Challenge: challenge,
		}
		totalAllow += allow
		totalBlock += block
		totalBlockWAF += blockWAF
		totalBlockBot += blockBot
		totalChallenge += challenge
		trace.addResultRow()
	}
	if err := rows.Err(); err != nil {
		trace.finish(err)
		return TrafficAnalyticsResponse{}, err
	}
	trace.finish(nil)

	data := generateTimeBuckets(rangeParam, days, dataMap, timeFormat)

	response := TrafficAnalyticsResponse{Range: rangeParam, Data: data}
	response.Summary.Total = totalAllow + totalBlock + totalChallenge
	response.Summary.Allow = totalAllow
	response.Summary.Block = totalBlock
	response.Summary.BlockWAF = totalBlockWAF
	response.Summary.BlockBot = totalBlockBot
	response.Summary.Challenge = totalChallenge
	return response, nil
}

func generateTimeBuckets(rangeParam string, days int, dataMap map[string]*TrafficDataPoint, timeFormat string) []TrafficDataPoint {
	var data []TrafficDataPoint
	now := time.Now()

	if rangeParam == "1d" {
		for i := 23; i >= 0; i-- {
			t := now.Add(-time.Duration(i) * time.Hour)
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
			key := t.Format(timeFormat)
			if point, exists := dataMap[key]; exists {
				data = append(data, *point)
			} else {
				data = append(data, TrafficDataPoint{Timestamp: t.Format(time.RFC3339), Label: formatLabel(t, rangeParam)})
			}
		}
	} else {
		for i := days - 1; i >= 0; i-- {
			t := now.AddDate(0, 0, -i)
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
			key := t.Format(timeFormat)
			if point, exists := dataMap[key]; exists {
				data = append(data, *point)
			} else {
				data = append(data, TrafficDataPoint{Timestamp: t.Format(time.RFC3339), Label: formatLabel(t, rangeParam)})
			}
		}
	}
	return data
}

func formatLabel(t time.Time, rangeParam string) string {
	if rangeParam == "1d" {
		return t.Format("15:04")
	}
	monthNames := []string{"", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	return monthNames[t.Month()] + " " + t.Format("2")
}

type ThreatEntry struct {
	Category string `json:"category"`
	Count    uint64 `json:"count"`
}

func (h *AnalyticsHandler) GetTopThreats(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}
	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}
	appID := r.URL.Query().Get("app_id")
	defer startAnalyticsEndpointTrace("dashboard.threats", rangeParam, appID, config.GetAppConfig().LogInfo)()
	threats, err := h.threatsCache.getNamed(r.Context(), "dashboard.top_threats", rangeParam+":"+appID, func(ctx context.Context) ([]ThreatEntry, error) {
		return h.loadTopThreats(ctx, rangeParam, appID)
	})
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to query threats")
		return
	}
	respondJSON(w, http.StatusOK, threats)
}

func (h *AnalyticsHandler) loadTopThreats(ctx context.Context, rangeParam, appIDThreats string) ([]ThreatEntry, error) {
	where, _, _, _ := rangeToWhereClause(rangeParam)
	if appIDThreats != "" {
		where += " AND app_id = '" + sanitizeAppID(appIDThreats) + "'"
	}

	query := `SELECT reason
		FROM waf_events
		WHERE ` + where + `
			AND action IN ('block', 'challenge')
			AND reason != ''
		LIMIT 10000
	`

	trace := newAnalyticsQueryTrace("dashboard.threats", "top_threat_reasons", rangeParam, appIDThreats, config.GetAppConfig().LogInfo)
	rows, err := h.logger.Conn().Query(trace.context(ctx), query)
	if err != nil {
		trace.finish(err)
		return nil, err
	}
	defer rows.Close()

	categoryCount := make(map[string]uint64)

	for rows.Next() {
		var reason string
		if err := rows.Scan(&reason); err != nil {
			trace.finish(err)
			return nil, err
		}

		segments := splitReason(reason)
		bestCategory := ""
		bestScore := -1

		for _, seg := range segments {
			name, hasScore := parseReasonSegment(seg)
			if name == "" || name == "total" || name == "scoring_engine" {
				continue
			}
			normalized := normalizeCategory(name)
			if normalized == "" {
				continue
			}

			score := 0
			if hasScore {
				score = extractSegmentScore(seg)
			}

			if score > bestScore || (score == bestScore && bestCategory == "") {
				bestScore = score
				bestCategory = normalized
			}
		}

		if bestCategory != "" {
			categoryCount[bestCategory]++
		}
		trace.addResultRow()
	}
	if err := rows.Err(); err != nil {
		trace.finish(err)
		return nil, err
	}
	trace.finish(nil)

	threats := make([]ThreatEntry, 0, len(categoryCount))
	for cat, cnt := range categoryCount {
		threats = append(threats, ThreatEntry{Category: cat, Count: cnt})
	}
	sortThreats(threats)

	return threats, nil
}

func splitReason(reason string) []string {
	result := make([]string, 0, 8)
	start := 0
	for i := 0; i < len(reason); i++ {
		if reason[i] == '|' {
			if i > start {
				result = append(result, reason[start:i])
			}
			start = i + 1
		}
	}
	if start < len(reason) {
		result = append(result, reason[start:])
	}
	return result
}

func parseReasonSegment(seg string) (string, bool) {
	// Find last colon
	lastColon := -1
	for i := len(seg) - 1; i >= 0; i-- {
		if seg[i] == ':' {
			lastColon = i
			break
		}
	}
	if lastColon <= 0 {
		return seg, false
	}
	after := seg[lastColon+1:]
	// Check if after colon is a number (possibly negative)
	if len(after) == 0 {
		return seg, false
	}
	start := 0
	if after[0] == '-' {
		start = 1
	}
	if start >= len(after) {
		return seg, false
	}
	for i := start; i < len(after); i++ {
		if after[i] < '0' || after[i] > '9' {
			return seg, false
		}
	}
	return seg[:lastColon], true
}

// dominantCategoryFromReason finds the category with the highest score in a reason string.
// Returns the normalized dominant category (e.g. "bot_detection", "waf_rule").
func dominantCategoryFromReason(reason string) string {
	segments := splitReason(reason)
	bestCategory := ""
	bestScore := -1

	for _, seg := range segments {
		name, hasScore := parseReasonSegment(seg)
		if name == "" || name == "total" || name == "scoring_engine" {
			continue
		}
		normalized := normalizeCategory(name)
		if normalized == "" {
			continue
		}

		score := 0
		if hasScore {
			score = extractSegmentScore(seg)
		}

		if score > bestScore || (score == bestScore && bestCategory == "") {
			bestScore = score
			bestCategory = normalized
		}
	}
	return bestCategory
}

// extractSegmentScore returns the numeric score from a reason segment like "bot_detection:39".
func extractSegmentScore(seg string) int {
	lastColon := -1
	for i := len(seg) - 1; i >= 0; i-- {
		if seg[i] == ':' {
			lastColon = i
			break
		}
	}
	if lastColon < 0 || lastColon >= len(seg)-1 {
		return 0
	}
	after := seg[lastColon+1:]
	negative := false
	start := 0
	if after[0] == '-' {
		negative = true
		start = 1
	}
	if start >= len(after) {
		return 0
	}
	val := 0
	for i := start; i < len(after); i++ {
		if after[i] < '0' || after[i] > '9' {
			return 0
		}
		val = val*10 + int(after[i]-'0')
	}
	if negative {
		val = -val
	}
	return val
}

func normalizeCategory(name string) string {
	switch {
	case name == "bot_detection" || name == "bot_score" || name == "bot_composite":
		return "bot_detection"
	case name == "waf_anomaly" || len(name) >= 9 && name[:9] == "owasp_crs":
		return "waf_rule"
	case name == "ip_reputation" || name == "datacenter_asn" || name == "cloud_provider":
		return "ip_reputation"
	case name == "protocol_anomaly":
		return "protocol_anomaly"
	case name == "rate_limit" || (len(name) > 10 && name[:10] == "rate_limit"):
		return "rate_limit"
	case len(name) >= 4 && name[:4] == "rule":
		return "custom_rule"
	case len(name) >= 14 && name[:14] == "ip_access_rule":
		return "ip_access"
	default:
		return ""
	}
}

func sortThreats(threats []ThreatEntry) {
	for i := 0; i < len(threats); i++ {
		for j := i + 1; j < len(threats); j++ {
			if threats[j].Count > threats[i].Count {
				threats[i], threats[j] = threats[j], threats[i]
			}
		}
	}
}

type DashboardInsightsResponse struct {
	TopIPs       []IPInsight       `json:"top_ips"`
	TopHosts     []HostInsight     `json:"top_hosts"`
	TopCountries []CountryInsight  `json:"top_countries"`
	TopProviders []ProviderInsight `json:"top_providers"`
	DeviceTypes  []DeviceInsight   `json:"device_types"`
	OSTypes      []OSInsight       `json:"os_types"`
}

type IPInsight struct {
	IP    string `json:"ip"`
	Count uint64 `json:"count"`
}

type HostInsight struct {
	Host  string `json:"host"`
	Count uint64 `json:"count"`
}

type CountryInsight struct {
	Country   string  `json:"country"`
	Total     uint64  `json:"total"`
	Blocked   uint64  `json:"blocked"`
	BlockRate float64 `json:"block_rate"`
}

type ProviderInsight struct {
	Provider   string  `json:"provider"`
	Total      uint64  `json:"total"`
	Blocked    uint64  `json:"blocked"`
	Challenged uint64  `json:"challenged"`
	BlockRate  float64 `json:"block_rate"`
	ThreatRate float64 `json:"threat_rate"`
}

type DeviceInsight struct {
	Device string `json:"device"`
	Count  uint64 `json:"count"`
}

type OSInsight struct {
	OS    string `json:"os"`
	Count uint64 `json:"count"`
}

func (h *AnalyticsHandler) GetDashboardInsights(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	appID := r.URL.Query().Get("app_id")
	defer startAnalyticsEndpointTrace("dashboard.insights", rangeParam, appID, config.GetAppConfig().LogInfo)()

	cacheKey := rangeParam + ":" + appID
	resp, err := h.insightsCache.getNamed(r.Context(), "dashboard.insights", cacheKey, func(loadCtx context.Context) (DashboardInsightsResponse, error) {
		return h.loadDashboardInsights(loadCtx, rangeParam, appID)
	})
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to query dashboard insights")
		return
	}
	respondJSON(w, http.StatusOK, resp)
}

func (h *AnalyticsHandler) loadDashboardInsights(ctx context.Context, rangeParam, appID string) (DashboardInsightsResponse, error) {
	query, args := buildDashboardInsightsQuery(rangeParam, appID)
	trace := newAnalyticsQueryTrace("dashboard.insights", "grouped_dimensions", rangeParam, appID, config.GetAppConfig().LogInfo)
	rows, err := h.logger.Conn().Query(trace.context(ctx), query, args...)
	if err != nil {
		trace.finish(err)
		return DashboardInsightsResponse{}, err
	}
	defer rows.Close()

	resp := DashboardInsightsResponse{
		TopIPs: []IPInsight{}, TopHosts: []HostInsight{}, TopCountries: []CountryInsight{},
		TopProviders: []ProviderInsight{}, DeviceTypes: []DeviceInsight{}, OSTypes: []OSInsight{},
	}
	for rows.Next() {
		var dimension, value string
		var total, blocked, challenged uint64
		if err := rows.Scan(&dimension, &value, &total, &blocked, &challenged); err != nil {
			trace.finish(err)
			return DashboardInsightsResponse{}, err
		}
		trace.addResultRow()

		switch dimension {
		case "ip":
			if len(resp.TopIPs) < 20 {
				resp.TopIPs = append(resp.TopIPs, IPInsight{IP: value, Count: total})
			}
		case "host":
			if len(resp.TopHosts) < 20 {
				resp.TopHosts = append(resp.TopHosts, HostInsight{Host: value, Count: total})
			}
		case "country":
			if len(resp.TopCountries) < 15 {
				resp.TopCountries = append(resp.TopCountries, CountryInsight{Country: value, Total: total, Blocked: blocked, BlockRate: percent(blocked, total)})
			}
		case "provider":
			if len(resp.TopProviders) < 15 {
				resp.TopProviders = append(resp.TopProviders, ProviderInsight{Provider: value, Total: total, Blocked: blocked, Challenged: challenged, BlockRate: percent(blocked, total), ThreatRate: percent(blocked+challenged, total)})
			}
		case "device":
			resp.DeviceTypes = append(resp.DeviceTypes, DeviceInsight{Device: value, Count: total})
		case "os":
			resp.OSTypes = append(resp.OSTypes, OSInsight{OS: value, Count: total})
		}
	}
	if err := rows.Err(); err != nil {
		trace.finish(err)
		return DashboardInsightsResponse{}, err
	}
	trace.finish(nil)
	return resp, nil
}

func percent(part, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return float64(part) / float64(total) * 100
}

type ChallengeStatsResponse struct {
	Total  uint64  `json:"total"`
	Solved uint64  `json:"solved"`
	Failed uint64  `json:"failed"`
	Issued uint64  `json:"issued"`
	Rate   float64 `json:"rate"`
}

func (h *AnalyticsHandler) GetChallengeStats(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if rangeParam != "1d" && rangeParam != "7d" && rangeParam != "30d" {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	var interval string
	switch rangeParam {
	case "1d":
		interval = "1"
	case "7d":
		interval = "7"
	case "30d":
		interval = "30"
	}

	query := `SELECT
		countIf(action IN ('challenge', 'challenge_solved', 'challenge_failed')) as total,
		countIf(action = 'challenge_solved') as solved,
		countIf(action = 'challenge_failed') as failed,
		countIf(action = 'challenge') as issued
		FROM waf_events
		WHERE ts >= now() - toIntervalDay(` + interval + `)`

	var total, solved, failed, issued uint64
	row := h.logger.Conn().QueryRow(context.Background(), query)
	if err := row.Scan(&total, &solved, &failed, &issued); err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query challenge stats")
		return
	}

	rate := float64(0)
	if total > 0 {
		rate = float64(solved) / float64(total) * 100
	}

	respondJSON(w, http.StatusOK, ChallengeStatsResponse{
		Total: total, Solved: solved, Failed: failed, Issued: issued, Rate: rate,
	})
}

type TopBlockedBotsResponse struct {
	UA    string `json:"ua"`
	Count uint64 `json:"count"`
}

func (h *AnalyticsHandler) GetTopBlockedBots(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		rangeParam = "7d"
	}

	where, _, _, _ := rangeToWhereClause(rangeParam)

	query := `SELECT ua, count() as cnt FROM waf_events
		WHERE ` + where + `
		AND action = 'block'
		AND reason LIKE '%bot%'
		AND ua != ''
		GROUP BY ua ORDER BY cnt DESC LIMIT 20`

	rows, err := h.logger.Conn().Query(context.Background(), query)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query blocked bots")
		return
	}
	defer rows.Close()

	var bots []TopBlockedBotsResponse
	for rows.Next() {
		var ua string
		var cnt uint64
		if rows.Scan(&ua, &cnt) == nil {
			bots = append(bots, TopBlockedBotsResponse{UA: ua, Count: cnt})
		}
	}

	if bots == nil {
		bots = []TopBlockedBotsResponse{}
	}

	respondJSON(w, http.StatusOK, bots)
}

type WAFStatsResponse struct {
	Blocked    uint64 `json:"blocked"`
	Challenged uint64 `json:"challenged"`
}

func (h *AnalyticsHandler) GetWAFStats(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}
	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if rangeParam != "1d" && rangeParam != "7d" && rangeParam != "30d" {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}
	defer startAnalyticsEndpointTrace("dashboard.waf_stats", rangeParam, "", config.GetAppConfig().LogInfo)()
	stats, err := h.wafStatsCache.getNamed(r.Context(), "dashboard.waf_stats", rangeParam, func(ctx context.Context) (WAFStatsResponse, error) {
		return h.loadWAFStats(ctx, rangeParam)
	})
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		respondError(w, http.StatusInternalServerError, "Failed to query WAF stats")
		return
	}
	respondJSON(w, http.StatusOK, stats)
}

func (h *AnalyticsHandler) loadWAFStats(ctx context.Context, rangeParam string) (WAFStatsResponse, error) {
	var interval string
	switch rangeParam {
	case "1d":
		interval = "1"
	case "7d":
		interval = "7"
	case "30d":
		interval = "30"
	default:
		interval = "7"
	}

	query := `SELECT
		countIf(action = 'block' AND reason LIKE '%waf%') as blocked,
		countIf(action = 'challenge' AND reason LIKE '%waf%') as challenged
		FROM waf_events
		WHERE ts >= now() - toIntervalDay(` + interval + `)`

	var blocked, challenged uint64
	trace := newAnalyticsQueryTrace("dashboard.waf_stats", "waf_stats", rangeParam, "", config.GetAppConfig().LogInfo)
	row := h.logger.Conn().QueryRow(trace.context(ctx), query)
	if err := row.Scan(&blocked, &challenged); err != nil {
		trace.finish(err)
		return WAFStatsResponse{}, err
	}
	trace.addResultRow()
	trace.finish(nil)

	return WAFStatsResponse{Blocked: blocked, Challenged: challenged}, nil
}

type ThreatIPEntry struct {
	IP         string  `json:"ip"`
	Country    string  `json:"country"`
	ASNOrg     string  `json:"asn_org"`
	Total      uint64  `json:"total"`
	Blocked    uint64  `json:"blocked"`
	Challenged uint64  `json:"challenged"`
	BlockRate  float64 `json:"block_rate"`
}

type ThreatIPResponse struct {
	Items       []ThreatIPEntry `json:"items"`
	TotalIPs    uint64          `json:"total_ips"`
	TotalEvents uint64          `json:"total_events"`
}

func (h *AnalyticsHandler) GetThreatIPs(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	where, _, _, _ := rangeToWhereClause(rangeParam)
	appID := r.URL.Query().Get("app_id")
	if appID != "" {
		where += " AND app_id = '" + sanitizeAppID(appID) + "'"
	}

	query := `SELECT
		ip,
		any(country) as country,
		any(asn_org) as asn_org,
		count() as total,
		countIf(action = 'block') as blocked,
		countIf(action = 'challenge') as challenged
	FROM waf_events
	WHERE ` + where + `
		AND action IN ('block', 'challenge')
	GROUP BY ip
	ORDER BY total DESC
	LIMIT 50`

	rows, err := h.logger.Conn().Query(context.Background(), query)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query threat IPs")
		return
	}
	defer rows.Close()

	var items []ThreatIPEntry
	var totalEvents uint64

	for rows.Next() {
		var entry ThreatIPEntry
		if err := rows.Scan(&entry.IP, &entry.Country, &entry.ASNOrg, &entry.Total, &entry.Blocked, &entry.Challenged); err != nil {
			continue
		}
		if entry.Total > 0 {
			entry.BlockRate = float64(entry.Blocked) / float64(entry.Total) * 100
		}
		items = append(items, entry)
		totalEvents += entry.Total
	}

	if items == nil {
		items = []ThreatIPEntry{}
	}

	respondJSON(w, http.StatusOK, ThreatIPResponse{
		Items:       items,
		TotalIPs:    uint64(len(items)),
		TotalEvents: totalEvents,
	})
}

type WAFRuleEntry struct {
	RuleID     string `json:"rule_id"`
	Total      uint64 `json:"total"`
	Blocked    uint64 `json:"blocked"`
	Challenged uint64 `json:"challenged"`
	Allowed    uint64 `json:"allowed"`
}

type WAFRuleIntelResponse struct {
	Items []WAFRuleEntry `json:"items"`
}

func (h *AnalyticsHandler) GetWAFRuleIntel(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	where, _, _, _ := rangeToWhereClause(rangeParam)

	appID := r.URL.Query().Get("app_id")
	if appID != "" {
		where += " AND app_id = '" + sanitizeAppID(appID) + "'"
	}

	query := `SELECT pipeline_trace, action
	FROM waf_events
	WHERE ` + where + `
		AND pipeline_trace != ''
		AND pipeline_trace LIKE '%waf_anomaly","score":%'
	LIMIT 20000`

	rows, err := h.logger.Conn().Query(context.Background(), query)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query WAF rule intel")
		return
	}
	defer rows.Close()

	type ruleStat struct {
		Total      uint64
		Blocked    uint64
		Challenged uint64
		Allowed    uint64
	}
	ruleMap := make(map[string]*ruleStat)

	for rows.Next() {
		var traceStr, action string
		if err := rows.Scan(&traceStr, &action); err != nil {
			continue
		}

		ruleIDs := extractRuleIDsFromTrace(traceStr)
		for _, ruleID := range ruleIDs {
			if ruleMap[ruleID] == nil {
				ruleMap[ruleID] = &ruleStat{}
			}
			st := ruleMap[ruleID]
			st.Total++
			switch action {
			case "block":
				st.Blocked++
			case "challenge":
				st.Challenged++
			default:
				st.Allowed++
			}
		}
	}

	items := make([]WAFRuleEntry, 0, len(ruleMap))
	for ruleID, st := range ruleMap {
		items = append(items, WAFRuleEntry{
			RuleID:     ruleID,
			Total:      st.Total,
			Blocked:    st.Blocked,
			Challenged: st.Challenged,
			Allowed:    st.Allowed,
		})
	}

	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].Total > items[i].Total {
				items[i], items[j] = items[j], items[i]
			}
		}
	}

	if len(items) > 20 {
		items = items[:20]
	}
	if items == nil {
		items = []WAFRuleEntry{}
	}

	respondJSON(w, http.StatusOK, WAFRuleIntelResponse{Items: items})
}

// extractRuleIDsFromTrace parses pipeline_trace JSON and collects all
// non-empty rule_id values from waf_anomaly stages.
// Handles comma-separated rule IDs (e.g. "942100,920280").
func extractRuleIDsFromTrace(traceStr string) []string {
	const ruleIDKey = `"rule_id":"`
	var ids []string
	search := traceStr
	for {
		pos := indexString(search, ruleIDKey)
		if pos < 0 {
			break
		}
		start := pos + len(ruleIDKey)
		end := start
		for end < len(search) && search[end] != '"' {
			end++
		}
		if end > start {
			ruleID := search[start:end]
			if ruleID != "" {
				// Split comma-separated rule IDs
				for _, id := range strings.Split(ruleID, ",") {
					id = strings.TrimSpace(id)
					if id != "" {
						ids = append(ids, id)
					}
				}
			}
		}
		if end >= len(search) {
			break
		}
		search = search[end+1:]
	}
	return ids
}

type ScoreBucket struct {
	Range string `json:"range"`
	Count uint64 `json:"count"`
}

type CategoryTrend struct {
	Label           string `json:"label"`
	IPReputation    uint64 `json:"ip_reputation"`
	BotDetection    uint64 `json:"bot_detection"`
	WAFAnomaly      uint64 `json:"waf_anomaly"`
	ProtocolAnomaly uint64 `json:"protocol_anomaly"`
}

type CategoryAverage struct {
	IPReputation    float64 `json:"ip_reputation"`
	BotDetection    float64 `json:"bot_detection"`
	WAFAnomaly      float64 `json:"waf_anomaly"`
	ProtocolAnomaly float64 `json:"protocol_anomaly"`
}

type ThreatSummaryResponse struct {
	ScoreDistribution []ScoreBucket   `json:"score_distribution"`
	CategoryTrend     []CategoryTrend `json:"category_trend"`
	CategoryAvg       CategoryAverage `json:"category_avg"`
}

func (h *AnalyticsHandler) GetThreatSummary(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	_, _, bucketFn, bucketCount := rangeToWhereClause(rangeParam)

	filter := trendWindowClause(rangeParam, bucketCount)
	if appID := r.URL.Query().Get("app_id"); appID != "" {
		filter += " AND app_id = '" + sanitizeAppID(appID) + "'"
	}

	buckets := make([]ScoreBucket, 0, len(threatScoreBuckets))
	countExprs := make([]string, 0, len(threatScoreBuckets))
	for _, def := range threatScoreBuckets {
		buckets = append(buckets, ScoreBucket{Range: def.Range})
		countExprs = append(countExprs, scoreBucketCountExpr(def))
	}

	scoreQuery := fmt.Sprintf(`SELECT %s
	FROM waf_events
	WHERE %s
		AND action IN ('block', 'challenge', 'allow')
		AND score >= %d`, strings.Join(countExprs, ", "), filter, threatScoreBuckets[0].Min)

	scoreRows, err := h.logger.Conn().Query(context.Background(), scoreQuery)
	if err != nil {
		config.GetAppConfig().LogError("[ThreatSummary] score distribution query failed (range=%s): %v", rangeParam, err)
	}
	if err == nil {
		defer scoreRows.Close()
		if scoreRows.Next() {
			counts := make([]uint64, len(buckets))
			dests := make([]any, 0, len(counts))
			for i := range counts {
				dests = append(dests, &counts[i])
			}
			if scanErr := scoreRows.Scan(dests...); scanErr == nil {
				for i, count := range counts {
					buckets[i].Count = count
				}
			} else {
				config.GetAppConfig().LogError("[ThreatSummary] score distribution scan failed (range=%s): %v", rangeParam, scanErr)
			}
		} else if rowErr := scoreRows.Err(); rowErr != nil {
			config.GetAppConfig().LogError("[ThreatSummary] score distribution query failed (range=%s): %v", rangeParam, rowErr)
		}
	}

	isMinuteBucket := rangeParam == "5min" || rangeParam == "15min" || rangeParam == "1h"
	var timeFormat string
	if isMinuteBucket {
		timeFormat = "2006-01-02T15:04:00Z"
	} else if rangeParam == "1d" {
		timeFormat = "2006-01-02T15:00:00Z"
	} else {
		timeFormat = "2006-01-02"
	}

	trendQuery := `SELECT ` + bucketFn + ` AS t,
		` + categoryReasonCountExpr("ip_reputation") + ` AS ip_reputation,
		` + categoryReasonCountExpr("bot_detection") + ` AS bot_detection,
		` + categoryReasonCountExpr("waf_rule") + ` AS waf_anomaly,
		` + categoryReasonCountExpr("protocol_anomaly") + ` AS protocol_anomaly
	FROM waf_events
	WHERE ` + filter + `
		AND action IN ('block', 'challenge')
		AND reason != ''
	GROUP BY t
	ORDER BY t`

	trendMap := make(map[string]*CategoryTrend)
	trendRows, err := h.logger.Conn().Query(context.Background(), trendQuery)
	if err != nil {
		config.GetAppConfig().LogError("[ThreatSummary] category trend query failed (range=%s): %v", rangeParam, err)
	}
	if err == nil {
		defer trendRows.Close()
		for trendRows.Next() {
			var t time.Time
			point := CategoryTrend{}
			if err := trendRows.Scan(&t, &point.IPReputation, &point.BotDetection, &point.WAFAnomaly, &point.ProtocolAnomaly); err != nil {
				continue
			}
			point.Label = formatLabelForRange(t, rangeParam)
			trendMap[t.Format(timeFormat)] = &point
		}
		if rowErr := trendRows.Err(); rowErr != nil {
			config.GetAppConfig().LogError("[ThreatSummary] category trend query failed (range=%s): %v", rangeParam, rowErr)
		}
	}

	trend := generateCategoryTrendBuckets(rangeParam, bucketCount, trendMap, timeFormat, time.Now())

	avgQuery := `SELECT ` + categoryScoreSumExpr("ip_reputation") + `,
		` + categoryScoreSumExpr("bot_detection") + `,
		` + categoryScoreSumExpr("waf_rule") + `,
		` + categoryScoreSumExpr("protocol_anomaly") + `
	FROM waf_events
	WHERE ` + filter + `
		AND action IN ('block', 'challenge')
		AND reason != ''`

	var totalScoreIPRep, totalScoreBot, totalScoreWAF, totalScoreProto int64
	avgRows, err := h.logger.Conn().Query(context.Background(), avgQuery)
	if err != nil {
		config.GetAppConfig().LogError("[ThreatSummary] category average query failed (range=%s): %v", rangeParam, err)
	}
	if err == nil {
		defer avgRows.Close()
		if avgRows.Next() {
			if scanErr := avgRows.Scan(&totalScoreIPRep, &totalScoreBot, &totalScoreWAF, &totalScoreProto); scanErr != nil {
				config.GetAppConfig().LogError("[ThreatSummary] category average scan failed (range=%s): %v", rangeParam, scanErr)
			}
		} else if rowErr := avgRows.Err(); rowErr != nil {
			config.GetAppConfig().LogError("[ThreatSummary] category average query failed (range=%s): %v", rangeParam, rowErr)
		}
	}

	var avg CategoryAverage
	totalAvg := float64(totalScoreIPRep) + float64(totalScoreBot) + float64(totalScoreWAF) + float64(totalScoreProto)
	if totalAvg > 0 {
		avg.IPReputation = float64(totalScoreIPRep) / totalAvg * 100
		avg.BotDetection = float64(totalScoreBot) / totalAvg * 100
		avg.WAFAnomaly = float64(totalScoreWAF) / totalAvg * 100
		avg.ProtocolAnomaly = float64(totalScoreProto) / totalAvg * 100
	}

	respondJSON(w, http.StatusOK, ThreatSummaryResponse{
		ScoreDistribution: buckets,
		CategoryTrend:     trend,
		CategoryAvg:       avg,
	})
}
func indexString(s, sub string) int {
	if len(sub) > len(s) {
		return -1
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

type scoreBucketDef struct {
	Range string
	Min   int
	Max   int
}

var threatScoreBuckets = []scoreBucketDef{
	{Range: "0–19", Min: 0, Max: 19},
	{Range: "20–39", Min: 20, Max: 39},
	{Range: "40–49", Min: 40, Max: 49},
	{Range: "50–59", Min: 50, Max: 59},
	{Range: "60–79", Min: 60, Max: 79},
	{Range: "80–100", Min: 80, Max: 100},
}

var categoryReasonPatterns = map[string][]string{
	"ip_reputation":    {"ip_reputation", "datacenter_asn", "cloud_provider"},
	"bot_detection":    {"bot_detection", "bot_score", "bot_composite"},
	"waf_rule":         {"waf_anomaly", "owasp_crs%"},
	"protocol_anomaly": {"protocol_anomaly"},
}

func scoreBucketCountExpr(def scoreBucketDef) string {
	return fmt.Sprintf("countIf(score >= %d AND score <= %d)", def.Min, def.Max)
}

func reasonPatternCovers(pattern, name string) bool {
	if strings.HasSuffix(pattern, "%") {
		return strings.HasPrefix(name, strings.TrimSuffix(pattern, "%"))
	}
	return pattern == name
}

func reasonScoreRegex(pattern string) string {
	if strings.HasSuffix(pattern, "%") {
		return strings.TrimSuffix(pattern, "%") + "[A-Za-z0-9_-]*"
	}
	return pattern
}

func categoryReasonCountExpr(category string) string {
	return "countIf(" + categoryReasonPredicate(category) + ")"
}

func categoryReasonPredicate(category string) string {
	patterns := categoryReasonPatterns[category]
	parts := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		parts = append(parts, "reason LIKE '%"+pattern+":%'")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func categoryScoreSumExpr(category string) string {
	patterns := categoryReasonPatterns[category]
	parts := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		parts = append(parts, "ifNull(sum(toInt64OrZero(extract(reason, '"+reasonScoreRegex(pattern)+":(-?[0-9]+)'))), 0)")
	}
	return "(" + strings.Join(parts, " + ") + ")"
}

func trendWindowClause(rangeParam string, bucketCount int) string {
	span := bucketCount - 1
	if span < 1 {
		span = 1
	}
	switch rangeParam {
	case "5min", "15min", "1h":
		return fmt.Sprintf("ts >= toStartOfMinute(now()) - interval %d minute", span)
	case "1d":
		return fmt.Sprintf("ts >= toStartOfHour(now()) - interval %d hour", span)
	default:
		return fmt.Sprintf("ts >= toDate(now()) - interval %d day", span)
	}
}

func trendBucketStart(rangeParam string, now time.Time, back int) time.Time {
	switch rangeParam {
	case "5min", "15min", "1h":
		return now.Add(-time.Duration(back) * time.Minute).Truncate(time.Minute)
	case "1d":
		t := now.Add(-time.Duration(back) * time.Hour)
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
	default:
		t := now.AddDate(0, 0, -back)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	}
}

func generateCategoryTrendBuckets(rangeParam string, bucketCount int, dataMap map[string]*CategoryTrend, timeFormat string, now time.Time) []CategoryTrend {
	data := make([]CategoryTrend, 0, bucketCount)
	for i := bucketCount - 1; i >= 0; i-- {
		t := trendBucketStart(rangeParam, now, i)
		if point, ok := dataMap[t.Format(timeFormat)]; ok {
			data = append(data, *point)
			continue
		}
		data = append(data, CategoryTrend{Label: formatLabelForRange(t, rangeParam)})
	}
	return data
}

type CustomRuleEntry struct {
	RuleID     string `json:"rule_id"`
	RuleName   string `json:"rule_name"`
	Total      uint64 `json:"total"`
	Blocked    uint64 `json:"blocked"`
	Challenged uint64 `json:"challenged"`
	Allowed    uint64 `json:"allowed"`
}

type CustomRuleIntelResponse struct {
	Items []CustomRuleEntry `json:"items"`
}

func (h *AnalyticsHandler) GetCustomRuleIntel(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if rangeParam == "" {
		rangeParam = "7d"
	}
	if !validateRange(rangeParam) {
		respondError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	where, _, _, _ := rangeToWhereClause(rangeParam)
	appID := r.URL.Query().Get("app_id")
	if appID != "" {
		where += " AND app_id = '" + sanitizeAppID(appID) + "'"
	}

	// Fetch all reasons that contain a custom rule match.
	// Format: rule:ID:Name (e.g. rule:5:managed)
	query := `SELECT reason, action
	FROM waf_events
	WHERE ` + where + `
		AND reason LIKE '%rule:%'
		AND reason != ''
	LIMIT 20000`

	rows, err := h.logger.Conn().Query(context.Background(), query)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query custom rule intel")
		return
	}
	defer rows.Close()

	type ruleStat struct {
		Name       string
		Total      uint64
		Blocked    uint64
		Challenged uint64
		Allowed    uint64
	}
	ruleMap := make(map[string]*ruleStat)

	for rows.Next() {
		var reason, action string
		if err := rows.Scan(&reason, &action); err != nil {
			continue
		}

		// reason may be a pipe-separated string; find the rule:ID:Name segment
		segments := splitReason(reason)
		for _, seg := range segments {
			ruleID, ruleName := parseCustomRuleSegment(seg)
			if ruleID == "" {
				continue
			}
			if ruleMap[ruleID] == nil {
				ruleMap[ruleID] = &ruleStat{Name: ruleName}
			} else if ruleMap[ruleID].Name == "" && ruleName != "" {
				ruleMap[ruleID].Name = ruleName
			}
			st := ruleMap[ruleID]
			st.Total++
			switch action {
			case "block":
				st.Blocked++
			case "challenge":
				st.Challenged++
			default:
				st.Allowed++
			}
		}
	}

	items := make([]CustomRuleEntry, 0, len(ruleMap))
	for ruleID, st := range ruleMap {
		items = append(items, CustomRuleEntry{
			RuleID:     ruleID,
			RuleName:   st.Name,
			Total:      st.Total,
			Blocked:    st.Blocked,
			Challenged: st.Challenged,
			Allowed:    st.Allowed,
		})
	}

	// Sort by total desc
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].Total > items[i].Total {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	if len(items) > 20 {
		items = items[:20]
	}
	if items == nil {
		items = []CustomRuleEntry{}
	}

	respondJSON(w, http.StatusOK, CustomRuleIntelResponse{Items: items})
}

// parseCustomRuleSegment parses "rule:5:managed" → ("5", "managed")
// or "rule:5" → ("5", "")
// Ignores segments like "owasp_crs_rule:" or "custom_rule"
func parseCustomRuleSegment(seg string) (id, name string) {
	if len(seg) < 6 || seg[:5] != "rule:" {
		return "", ""
	}
	// skip "owasp_crs_rule:" or "ip_access_rule:" etc.
	for i := 5; i < len(seg); i++ {
		if seg[i] == ':' {
			break
		}
		if seg[i] < '0' || seg[i] > '9' {
			return "", ""
		}
	}
	rest := seg[5:]
	colonIdx := -1
	for i := 0; i < len(rest); i++ {
		if rest[i] == ':' {
			colonIdx = i
			break
		}
	}
	if colonIdx < 0 {
		return rest, ""
	}
	return rest[:colonIdx], rest[colonIdx+1:]
}
