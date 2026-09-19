package logger

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestLogScoreMarksUnscoredRequests(t *testing.T) {
	cases := []struct {
		in   int
		want int32
	}{
		{0, NoScore},
		{NoScore, NoScore},
		{-7, NoScore},
		{1, 1},
		{29, 29},
		{100, 100},
	}

	for _, c := range cases {
		if got := logScore(c.in); got != c.want {
			t.Fatalf("logScore(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestEventIDPreservesValidValueAndGeneratesFallback(t *testing.T) {
	const valid = "0199abcd-1234-7000-8000-123456789abc"
	if got := eventID(valid).String(); got != valid {
		t.Fatalf("eventID(valid) = %q", got)
	}
	if got := eventID(""); got == uuid.Nil {
		t.Fatal("eventID(empty) returned nil UUID")
	}
}

func TestInsertStatementCarriesEveryColumn(t *testing.T) {
	columns := []string{
		"ts", "ip", "host", "path", "ua", "action", "reason", "status",
		"latency", "pipeline_latency", "upstream_latency",
		"app_id", "country", "asn", "asn_org", "device_type", "os", "cache_hit", "pipeline_trace", "score",
		"local_latency", "event_id",
	}

	for _, col := range columns {
		if !strings.Contains(insertWafEvents, col) {
			t.Fatalf("insert statement is missing column %q", col)
		}
	}
}
