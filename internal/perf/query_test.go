package perf

import (
	"errors"
	"testing"
	"time"
)

var errSink = errors.New("sink unavailable")

func TestObserveQuerySummariesAndHitRate(t *testing.T) {
	c := testCollector()

	for i := 0; i < 10; i++ {
		c.ObserveQuery(QuerySample{
			Name:       "dashboard.insights",
			Source:     SourceCache,
			Range:      "30d",
			AppID:      "all",
			Status:     StatusHit,
			DurationUS: 5,
		})
	}
	for i := 0; i < 2; i++ {
		c.ObserveQuery(QuerySample{
			Name:       "dashboard.insights",
			Source:     SourceCache,
			Range:      "30d",
			AppID:      "all",
			Status:     StatusMiss,
			DurationUS: 400000,
		})
	}
	c.ObserveQuery(QuerySample{
		Name:       "dashboard.insights",
		Source:     SourceClickHouse,
		Range:      "30d",
		AppID:      "all",
		Status:     StatusOK,
		DurationUS: 386000,
		RowsRead:   558203,
		BytesRead:  50989733,
		ResultRows: 12,
	})
	c.ObserveQuery(QuerySample{
		Name:       "dashboard.traffic",
		Source:     SourceClickHouse,
		Range:      "1d",
		AppID:      "app-1",
		Status:     StatusError,
		DurationUS: 90000,
		Error:      "clickhouse timeout",
	})

	stats := c.QueryStats()
	if len(stats.Queries) != 2 {
		t.Fatalf("summaries = %d, want 2", len(stats.Queries))
	}

	if stats.Queries[0].Name != "dashboard.insights" {
		t.Fatalf("first summary = %q, want dashboard.insights (highest p95)", stats.Queries[0].Name)
	}

	insights := stats.Queries[0]
	if insights.Calls != 13 {
		t.Fatalf("insights calls = %d, want 13", insights.Calls)
	}
	if insights.Hits != 10 || insights.Misses != 2 {
		t.Fatalf("hits/misses = %d/%d, want 10/2", insights.Hits, insights.Misses)
	}
	if insights.HitRatePct < 83 || insights.HitRatePct > 84 {
		t.Fatalf("hit rate = %.1f%%, want ~83.3", insights.HitRatePct)
	}
	if insights.RowsRead != 558203 || insights.BytesRead != 50989733 {
		t.Fatalf("rows/bytes = %d/%d", insights.RowsRead, insights.BytesRead)
	}
	if insights.MaxUS < 386000 || insights.MaxUS > 400000 {
		t.Fatalf("max = %dus, want about 400000", insights.MaxUS)
	}

	traffic := stats.Queries[1]
	if traffic.Errors != 1 {
		t.Fatalf("traffic errors = %d, want 1", traffic.Errors)
	}
	if stats.Samples[0].Name != "dashboard.traffic" {
		t.Fatalf("newest sample = %q, want dashboard.traffic", stats.Samples[0].Name)
	}
	if stats.Retained != 14 {
		t.Fatalf("retained = %d, want 14", stats.Retained)
	}
}

func TestQuerySamplesRingIsBounded(t *testing.T) {
	c := testCollector()

	for i := 0; i < defaultQuerySamples+3; i++ {
		c.ObserveQuery(QuerySample{Name: "dashboard.traffic", Source: SourceCache, Status: StatusHit, TS: time.Now()})
	}

	samples := c.QuerySamples()
	if len(samples) != defaultQuerySamples {
		t.Fatalf("samples = %d, want %d", len(samples), defaultQuerySamples)
	}
}

func TestObserveQueryIgnoredWhenDisabled(t *testing.T) {
	c := New() // disabled
	c.ObserveQuery(QuerySample{Name: "dashboard.insights", Status: StatusOK, DurationUS: 1000})

	stats := c.QueryStats()
	if len(stats.Queries) != 0 || stats.Retained != 0 {
		t.Fatalf("disabled collector recorded queries: %+v", stats)
	}
}

func TestObserveQueryUsesProvidedTimestamp(t *testing.T) {
	c := testCollector()
	ts := time.Date(2026, 9, 19, 8, 0, 0, 0, time.UTC)
	c.ObserveQuery(QuerySample{Name: "dashboard.insights", Source: SourceClickHouse, Status: StatusOK, DurationUS: 1500, TS: ts})

	if got := c.QuerySamples()[0].TS; !got.Equal(ts) {
		t.Fatalf("timestamp = %v, want %v", got, ts)
	}
	if seen := c.QueryStats().Queries[0].LastSeenTS; !seen.Equal(ts) {
		t.Fatalf("last seen = %v, want %v", seen, ts)
	}
}

func TestHostFlushSendsQueuedSamplesToSink(t *testing.T) {
	c := testCollector()

	var got int
	var batches [][]HostSample
	c.SetHostSink(func(samples []HostSample) error {
		got += len(samples)
		batches = append(batches, samples)
		return nil
	})

	c.queueHostSample(HostSample{TS: time.Now(), CPUBusyPct: 12})
	c.queueHostSample(HostSample{TS: time.Now(), CPUBusyPct: 21})

	c.flushHost(false)

	if got != 2 {
		t.Fatalf("sink received %d samples, want 2", got)
	}
	if len(batches) != 1 {
		t.Fatalf("sink called %d times, want 1", len(batches))
	}
	if _, err, pending := c.SinkStatus(); err != nil || pending != 0 {
		t.Fatalf("sink status = %v, pending %d; want nil/0", err, pending)
	}
}

func TestHostFlushRetriesFailedBatchAndStaysBounded(t *testing.T) {
	c := testCollector()

	attempts := 0
	c.SetHostSink(func(samples []HostSample) error {
		attempts++
		return errSink
	})

	for i := 0; i < 5; i++ {
		c.queueHostSample(HostSample{TS: time.Now()})
	}

	c.flushHost(false)

	if attempts != 1 {
		t.Fatalf("sink attempts = %d, want 1", attempts)
	}
	if _, err, pending := c.SinkStatus(); err != errSink || pending != 5 {
		t.Fatalf("status = %v, pending %d; want sink error and 5 pending", err, pending)
	}

	// A permanently broken sink must not grow the queue past the cap.
	for i := 0; i < maxUnsentHostSamples+50; i++ {
		c.queueHostSample(HostSample{TS: time.Now()})
	}
	if _, _, pending := c.SinkStatus(); pending > maxUnsentHostSamples {
		t.Fatalf("pending = %d, want <= %d", pending, maxUnsentHostSamples)
	}
}

func TestHostFlushWithoutSinkIsNoOp(t *testing.T) {
	c := testCollector()
	c.queueHostSample(HostSample{TS: time.Now()})

	c.flushHost(false)

	if _, _, pending := c.SinkStatus(); pending != 1 {
		t.Fatalf("pending = %d, want 1 (samples kept until a sink exists)", pending)
	}
}
