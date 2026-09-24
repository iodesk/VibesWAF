package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/iodesk/VibesWAF/internal/perf"
)

func TestPerformanceEngineEndpointReportsCollectedStages(t *testing.T) {
	handler := NewPerformanceHandler()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/performance/engine", nil)
	handler.GetEngine(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q, want application/json", ct)
	}

	var body perf.EngineStats
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, w.Body.String())
	}

	// The collector is process-wide, so the endpoint must at least expose the
	// documented shape with a sane slow-request floor.
	if body.SlowFloorUS <= 0 {
		t.Fatalf("slow_floor_us = %d, want > 0", body.SlowFloorUS)
	}
	if body.SlowSamples == nil {
		t.Fatal("slow_samples must be an array, got null")
	}
}

func TestPerformanceQueriesEndpointReportsTelemetry(t *testing.T) {
	handler := NewPerformanceHandler()

	perf.ObserveQuery(perf.QuerySample{
		Name:       "dashboard.insights",
		Source:     perf.SourceClickHouse,
		Range:      "30d",
		AppID:      "all",
		Status:     perf.StatusOK,
		DurationUS: 386000,
		RowsRead:   558203,
		BytesRead:  50989733,
		ResultRows: 12,
	})

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/performance/queries", nil)
	handler.GetQueries(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var body perf.QueryStats
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, w.Body.String())
	}
	if len(body.Queries) == 0 {
		t.Fatal("expected at least one query summary")
	}
	if body.Retained == 0 {
		t.Fatal("expected retained raw samples")
	}

	found := false
	for _, q := range body.Queries {
		if q.Name == "dashboard.insights" {
			found = true
			if q.RowsRead == 0 || q.BytesRead == 0 {
				t.Fatalf("summary missing read counters: %+v", q)
			}
		}
	}
	if !found {
		t.Fatalf("dashboard.insights summary missing: %+v", body.Queries)
	}
}

func TestPerformanceRedisEndpointReportsCommands(t *testing.T) {
	handler := NewPerformanceHandler()

	perf.ObserveRedisOp("get", 3*time.Millisecond, nil)
	perf.ObserveRedisOp("incr_cooldown", 250*time.Microsecond, context.DeadlineExceeded)
	perf.SetPoolProvider(func() (map[string]uint64, error) {
		return map[string]uint64{"total_conns": 12, "idle_conns": 11}, nil
	})

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/performance/redis", nil)
	handler.GetRedis(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var body perf.RedisStats
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, w.Body.String())
	}

	var get *perf.RedisOpSummary
	for i := range body.Ops {
		if body.Ops[i].Op == "get" {
			get = &body.Ops[i]
		}
	}
	if get == nil {
		t.Fatalf("get summary missing: %+v", body.Ops)
	}
	if get.Calls == 0 {
		t.Fatal("get calls were not counted")
	}
	if body.Pool["total_conns"] != 12 {
		t.Fatalf("pool not reported: %+v", body.Pool)
	}
	if len(body.SlowOps) == 0 {
		t.Fatal("expected the 3ms command in the slow list")
	}
}

func TestPerformanceResetEndpointClearsCollection(t *testing.T) {
	handler := NewPerformanceHandler()

	perf.ObserveQuery(perf.QuerySample{Name: "dashboard.insights", Source: perf.SourceClickHouse, Status: perf.StatusOK, DurationUS: 1000})
	if perf.SnapshotQueries().Retained == 0 {
		t.Fatal("setup failed: nothing collected before reset")
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/performance/reset", nil)
	handler.ResetCollection(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if retained := perf.SnapshotQueries().Retained; retained != 0 {
		t.Fatalf("retained after reset = %d, want 0", retained)
	}
	if stats := perf.SnapshotEngine(); stats.Requests != 0 {
		t.Fatalf("engine requests after reset = %d, want 0", stats.Requests)
	}
}

func TestPerformanceHostEndpointReportsSamples(t *testing.T) {
	handler := NewPerformanceHandler()

	perf.StartHostSampler(0)
	defer perf.Stop()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/performance/host", nil)
	handler.GetHost(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var body struct {
		Samples []perf.HostSample `json:"samples"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, w.Body.String())
	}
	if len(body.Samples) == 0 {
		t.Fatal("expected at least one host sample")
	}

	latest := body.Samples[len(body.Samples)-1]
	if latest.Goroutines <= 0 {
		t.Fatalf("goroutines = %d, want > 0", latest.Goroutines)
	}
	if latest.TS.IsZero() {
		t.Fatal("host sample has no timestamp")
	}
}
