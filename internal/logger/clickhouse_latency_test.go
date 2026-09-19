package logger

import (
	"strings"
	"testing"
	"time"
)

func TestLocalLatencyCoversTheWholeRequest(t *testing.T) {
	cases := []struct {
		name     string
		total    time.Duration
		pipeline time.Duration
		upstream time.Duration
		want     int
	}{
		{"default page without upstream", 24 * time.Millisecond, 6 * time.Millisecond, 0, 18},
		{"fully explained by engine and upstream", 1036 * time.Millisecond, 7 * time.Millisecond, 1029 * time.Millisecond, 0},
		{"blocked page served locally", 3 * time.Millisecond, 1 * time.Millisecond, 0, 2},
		{"parts longer than the total", 5 * time.Millisecond, 4 * time.Millisecond, 4 * time.Millisecond, 0},
		{"sub-millisecond remainder", 3 * time.Millisecond, 1 * time.Millisecond, 1 * time.Millisecond, 1},
	}

	for _, c := range cases {
		if got := LocalLatency(c.total, c.pipeline, c.upstream); got != c.want {
			t.Fatalf("%s: LocalLatency(%v, %v, %v) = %d, want %d", c.name, c.total, c.pipeline, c.upstream, got, c.want)
		}
	}
}

func TestInsertStatementCarriesLocalLatency(t *testing.T) {
	if !strings.Contains(insertWafEvents, "local_latency") {
		t.Fatal("insert statement is missing local_latency")
	}
}
