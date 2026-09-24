package perf

import (
	"math"
	"runtime/metrics"
)

// schedSnapshot is a copy of the Go scheduler latency histogram
// ("/sched/latencies:seconds"), which measures how long goroutines waited to be
// run — the process-side half of a stall.
type schedSnapshot struct {
	counts []uint64
	bounds []float64
}

// schedDelta is the scheduler latency observed during one sampling interval.
type schedDelta struct {
	samples uint64
	p99ms   float64
	maxms   float64
}

var schedMetric = []metrics.Sample{{Name: "/sched/latencies:seconds"}}

// readSchedLatency copies the current scheduler latency histogram.
func readSchedLatency() schedSnapshot {
	metrics.Read(schedMetric)
	value := schedMetric[0].Value
	if value.Kind() != metrics.KindFloat64Histogram {
		return schedSnapshot{}
	}
	hist := value.Float64Histogram()
	counts := make([]uint64, len(hist.Counts))
	copy(counts, hist.Counts)
	bounds := make([]float64, len(hist.Buckets))
	copy(bounds, hist.Buckets)
	return schedSnapshot{counts: counts, bounds: bounds}
}

// schedulerDelta converts two cumulative histograms into the latency seen in
// between. Percentiles are reported as the upper bound of the bucket the rank
// falls in, which is how runtime/metrics histograms are meant to be read.
func schedulerDelta(prev, cur schedSnapshot) schedDelta {
	if len(cur.counts) == 0 {
		return schedDelta{}
	}

	delta := make([]uint64, len(cur.counts))
	var total uint64
	for i := range cur.counts {
		var d uint64
		switch {
		case i < len(prev.counts) && cur.counts[i] >= prev.counts[i]:
			d = cur.counts[i] - prev.counts[i]
		case len(prev.counts) == 0:
			d = cur.counts[i]
		}
		delta[i] = d
		total += d
	}

	out := schedDelta{samples: total}
	if total == 0 {
		return out
	}

	rank := uint64(math.Ceil(float64(total) * 0.99))
	if rank == 0 {
		rank = 1
	}

	var acc uint64
	for i := range delta {
		acc += delta[i]
		if acc >= rank {
			out.p99ms = bucketBoundMS(cur, i)
			break
		}
	}

	for i := len(delta) - 1; i >= 0; i-- {
		if delta[i] > 0 {
			out.maxms = bucketBoundMS(cur, i)
			break
		}
	}

	return out
}

// bucketBoundMS returns the upper bound of a bucket in milliseconds. The last
// bucket is open ended, so its lower bound is reported instead.
func bucketBoundMS(snap schedSnapshot, index int) float64 {
	if len(snap.bounds) == 0 {
		return 0
	}
	if index+1 < len(snap.bounds) {
		return snap.bounds[index+1] * 1000
	}
	return snap.bounds[len(snap.bounds)-1] * 1000
}
