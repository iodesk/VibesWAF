package handler

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
)

func TestAnalyticsQueryTraceReportsWorkAndIdentity(t *testing.T) {
	var logged string
	trace := newAnalyticsQueryTrace(
		"dashboard.insights",
		"top_countries",
		"30d",
		"app-1",
		func(format string, args ...interface{}) { logged = fmt.Sprintf(format, args...) },
	)

	trace.addProgress(&clickhouse.Progress{Rows: 12, Bytes: 120})
	trace.addProgress(&clickhouse.Progress{Rows: 8, Bytes: 80})
	trace.addProfileEvents([]clickhouse.ProfileEvent{
		{Name: "PeakMemoryUsage", Value: 4096},
		{Name: "PeakMemoryUsage", Value: 2048},
	})
	trace.resultRows = 3
	trace.started = time.Now().Add(-25 * time.Millisecond)
	trace.finish(nil)

	for _, want := range []string{
		"endpoint=dashboard.insights",
		"query=top_countries",
		"range=30d",
		"app_id=app-1",
		"status=ok",
		"rows_read=20",
		"bytes_read=200",
		"peak_memory_bytes=4096",
		"result_rows=3",
		"query_id=analytics-",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log %q does not contain %q", logged, want)
		}
	}
}

func TestAnalyticsQueryTraceReportsFailure(t *testing.T) {
	var logged string
	trace := newAnalyticsQueryTrace(
		"dashboard.traffic",
		"traffic_buckets",
		"7d",
		"",
		func(format string, args ...interface{}) { logged = fmt.Sprintf(format, args...) },
	)

	trace.finish(context.DeadlineExceeded)

	for _, want := range []string{"status=error", "error=context deadline exceeded", "app_id=all"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log %q does not contain %q", logged, want)
		}
	}
}

func TestAnalyticsQueryTraceUsesRequestContextAndClickHouseCallbacks(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	trace := newAnalyticsQueryTrace("dashboard.waf_stats", "waf_stats", "1d", "", func(string, ...interface{}) {})
	ctx := trace.context(parent)

	cancel()
	if ctx.Err() != context.Canceled {
		t.Fatalf("query context error = %v, want context canceled", ctx.Err())
	}
}

func TestAnalyticsEndpointTraceReportsTotalLatency(t *testing.T) {
	var logged string
	finish := startAnalyticsEndpointTrace(
		"dashboard.insights",
		"7d",
		"app-1",
		func(format string, args ...interface{}) { logged = fmt.Sprintf(format, args...) },
	)
	finish()

	for _, want := range []string{
		"endpoint=dashboard.insights",
		"range=7d",
		"app_id=app-1",
		"duration_ms=",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log %q does not contain %q", logged, want)
		}
	}
}

func TestSanitizeAnalyticsLogValueKeepsLogOnOneLine(t *testing.T) {
	got := sanitizeAnalyticsLogValue("first\nsecond\r\nthird	tail")
	if strings.ContainsAny(got, "\r\n	") {
		t.Fatalf("sanitized value %q still contains a line-breaking character", got)
	}
}
