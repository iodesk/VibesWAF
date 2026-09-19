package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/iodesk/VibesWAF/internal/logger"
)

type LogHandler struct {
	logger *logger.Clickhouse
}

func NewLogHandler(logger *logger.Clickhouse) *LogHandler {
	return &LogHandler{
		logger: logger,
	}
}

func (h *LogHandler) ListLogs(w http.ResponseWriter, r *http.Request) {
	if h.logger == nil || h.logger.Conn() == nil {
		respondError(w, http.StatusServiceUnavailable, "ClickHouse not available")
		return
	}

	limit := parseLogBatchLimit(r.URL.Query().Get("limit"))
	cursorRaw := r.URL.Query().Get("cursor")

	action := r.URL.Query().Get("action")
	appID := r.URL.Query().Get("app_id")
	search := r.URL.Query().Get("q")
	reasonLike := r.URL.Query().Get("reason_like")
	traceLike := r.URL.Query().Get("trace_like")

	daysStr := r.URL.Query().Get("days")
	days := 0
	if daysStr != "" {
		if d, err := strconv.Atoi(daysStr); err == nil && d > 0 && d <= 90 {
			days = d
		}
	}

	query := "SELECT ts, event_id, ip, host, path, ua, action, reason, status, latency, pipeline_latency, upstream_latency, local_latency, app_id, country, asn, asn_org, device_type, os, pipeline_trace FROM waf_events WHERE 1=1"
	args := []interface{}{}

	if days > 0 {
		query += " AND ts >= now() - toIntervalDay(" + strconv.Itoa(days) + ")"
	}

	if action != "" {
		query += " AND action = ?"
		args = append(args, action)
	}

	if appID != "" {
		query += " AND app_id = ?"
		args = append(args, appID)
	}

	if reasonLike != "" {
		query += " AND reason LIKE ?"
		args = append(args, "%"+reasonLike+"%")
	}

	if traceLike != "" {
		query += " AND pipeline_trace LIKE ?"
		args = append(args, "%"+traceLike+"%")
	}

	if search != "" {
		s := "%" + strings.ToLower(search) + "%"
		query += " AND (ip LIKE ? OR lower(host) LIKE ? OR lower(path) LIKE ? OR lower(ua) LIKE ? OR lower(reason) LIKE ? OR lower(country) LIKE ? OR lower(app_id) LIKE ? OR lower(asn_org) LIKE ?)"
		args = append(args, s, s, s, s, s, s, s, s)
	}

	if cursorRaw != "" {
		cursor, err := decodeLogCursor(cursorRaw)
		if err != nil {
			respondError(w, http.StatusBadRequest, "Invalid cursor")
			return
		}
		predicate, cursorArgs := buildLogCursorPredicate(cursor)
		query += predicate
		args = append(args, cursorArgs...)
	}
	query += " ORDER BY ts DESC, event_id DESC LIMIT " + strconv.Itoa(limit+1)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rows, err := h.logger.Conn().Query(ctx, query, args...)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "Failed to query logs: "+err.Error())
		return
	}
	defer rows.Close()

	logs := make([]map[string]interface{}, 0)
	for rows.Next() {
		var ts time.Time
		var eventID, ip, host, path, ua, action, reason, appID, country, asnOrg, deviceType, os, pipelineTrace string
		var status uint16
		var latency, pipelineLatency, upstreamLatency, localLatency, asn uint32

		if err := rows.Scan(&ts, &eventID, &ip, &host, &path, &ua, &action, &reason, &status, &latency, &pipelineLatency, &upstreamLatency, &localLatency, &appID, &country, &asn, &asnOrg, &deviceType, &os, &pipelineTrace); err != nil {
			continue
		}

		logs = append(logs, map[string]interface{}{
			"event_id":         eventID,
			"ts":               ts.Format(time.RFC3339),
			"ip":               ip,
			"host":             host,
			"path":             path,
			"ua":               ua,
			"action":           action,
			"reason":           reason,
			"status":           status,
			"latency":          latency,
			"pipeline_latency": pipelineLatency,
			"upstream_latency": upstreamLatency,
			"local_latency":    localLatency,
			"app_id":           appID,
			"country":          country,
			"asn":              asn,
			"asn_org":          asnOrg,
			"device_type":      deviceType,
			"os":               os,
			"pipeline_trace":   pipelineTrace,
		})
	}

	logs, hasMore := trimLogBatch(logs, limit)
	nextCursor := ""
	if hasMore && len(logs) > 0 {
		last := logs[len(logs)-1]
		lastTS, _ := time.Parse(time.RFC3339, last["ts"].(string))
		nextCursor = encodeLogCursor(logCursor{TS: lastTS, ID: last["event_id"].(string)})
	}
	response := map[string]interface{}{
		"data":        logs,
		"has_more":    hasMore,
		"next_cursor": nextCursor,
	}

	respondJSON(w, http.StatusOK, response)
}
