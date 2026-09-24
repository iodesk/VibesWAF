package handler

import (
	"net/http"

	"github.com/iodesk/VibesWAF/internal/metrics"
	"github.com/iodesk/VibesWAF/internal/perf"
)

type PerformanceHandler struct{}

func NewPerformanceHandler() *PerformanceHandler {
	return &PerformanceHandler{}
}

// GetStats serves the in-process latency percentiles (5-minute window).
func (h *PerformanceHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, metrics.GetStats())
}

// GetEngine serves the collected pipeline measurements: per-stage latency
// aggregates plus the sampled breakdown of slow requests.
func (h *PerformanceHandler) GetEngine(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, perf.SnapshotEngine())
}

// GetQueries serves the collected query telemetry: per-endpoint latency
// aggregates, cache hit rate and the retained samples.
func (h *PerformanceHandler) GetQueries(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, perf.SnapshotQueries())
}

// GetLogger serves the log writer counters: queued, dropped and lost entries.
func (h *PerformanceHandler) GetLogger(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, perf.LoggerSnapshot())
}

// GetRedis serves the Redis command telemetry and the client pool counters.
func (h *PerformanceHandler) GetRedis(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, perf.SnapshotRedis())
}

// ResetCollection clears every collected measurement. It is an operator action
// (so a clean window can be observed) and never touches WAF state.
func (h *PerformanceHandler) ResetCollection(w http.ResponseWriter, r *http.Request) {
	perf.Reset()
	respondJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

// GetHost serves the retained host and process samples.
func (h *PerformanceHandler) GetHost(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]any{
		"samples": perf.SnapshotHost(),
	})
}
