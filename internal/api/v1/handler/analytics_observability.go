package handler

import (
	"context"
	"strings"
	"sync"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/google/uuid"
	"github.com/iodesk/VibesWAF/internal/perf"
)

type analyticsLogFunc func(string, ...interface{})

type analyticsQueryTrace struct {
	endpoint   string
	query      string
	rangeParam string
	appID      string
	queryID    string
	started    time.Time
	log        analyticsLogFunc

	mu              sync.Mutex
	rowsRead        uint64
	bytesRead       uint64
	peakMemoryBytes uint64
	resultRows      uint64
}

func newAnalyticsQueryTrace(endpoint, query, rangeParam, appID string, log analyticsLogFunc) *analyticsQueryTrace {
	if appID == "" {
		appID = "all"
	}
	return &analyticsQueryTrace{
		endpoint:   endpoint,
		query:      query,
		rangeParam: rangeParam,
		appID:      appID,
		queryID:    "analytics-" + uuid.NewString(),
		started:    time.Now(),
		log:        log,
	}
}

func (t *analyticsQueryTrace) context(parent context.Context) context.Context {
	return clickhouse.Context(
		parent,
		clickhouse.WithQueryID(t.queryID),
		clickhouse.WithProgress(t.addProgress),
		clickhouse.WithProfileEvents(t.addProfileEvents),
	)
}

func (t *analyticsQueryTrace) addProgress(progress *clickhouse.Progress) {
	t.mu.Lock()
	t.rowsRead += progress.Rows
	t.bytesRead += progress.Bytes
	t.mu.Unlock()
}

func (t *analyticsQueryTrace) addProfileEvents(events []clickhouse.ProfileEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, event := range events {
		if event.Name == "PeakMemoryUsage" && event.Value > 0 && uint64(event.Value) > t.peakMemoryBytes {
			t.peakMemoryBytes = uint64(event.Value)
		}
	}
}

func (t *analyticsQueryTrace) addResultRow() {
	t.mu.Lock()
	t.resultRows++
	t.mu.Unlock()
}

func (t *analyticsQueryTrace) finish(err error) {
	t.mu.Lock()
	rowsRead := t.rowsRead
	bytesRead := t.bytesRead
	peakMemoryBytes := t.peakMemoryBytes
	resultRows := t.resultRows
	t.mu.Unlock()

	status := "ok"
	errorText := "none"
	if err != nil {
		status = "error"
		errorText = sanitizeAnalyticsLogValue(err.Error())
	}

	perf.ObserveQuery(perf.QuerySample{
		Name:       t.endpoint,
		Source:     perf.SourceClickHouse,
		Range:      t.rangeParam,
		AppID:      t.appID,
		DurationUS: time.Since(t.started).Microseconds(),
		RowsRead:   rowsRead,
		BytesRead:  bytesRead,
		ResultRows: resultRows,
		Status:     status,
		Error:      errorText,
	})

	t.log(
		"[AnalyticsQuery] endpoint=%s query=%s range=%s app_id=%s status=%s duration_ms=%d rows_read=%d bytes_read=%d peak_memory_bytes=%d result_rows=%d query_id=%s error=%s",
		t.endpoint,
		t.query,
		t.rangeParam,
		t.appID,
		status,
		time.Since(t.started).Milliseconds(),
		rowsRead,
		bytesRead,
		peakMemoryBytes,
		resultRows,
		t.queryID,
		errorText,
	)
}

func startAnalyticsEndpointTrace(endpoint, rangeParam, appID string, log analyticsLogFunc) func() {
	if appID == "" {
		appID = "all"
	}
	started := time.Now()
	return func() {
		log(
			"[AnalyticsEndpoint] endpoint=%s range=%s app_id=%s duration_ms=%d",
			endpoint,
			rangeParam,
			appID,
			time.Since(started).Milliseconds(),
		)
	}
}

func sanitizeAnalyticsLogValue(value string) string {
	return strings.NewReplacer("\n", " ", "\r", " ", "	", " ").Replace(value)
}
