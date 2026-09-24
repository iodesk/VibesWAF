package logger

import (
	"strings"
	"testing"
)

func TestPerfSampleInsertCarriesEveryColumnInOrder(t *testing.T) {
	columns := []string{
		"ts", "cpu_busy_pct", "iowait_pct", "load1", "swap_in_pages", "swap_out_pages",
		"rss_bytes", "goroutines", "num_gc", "gc_pause_ms", "fds",
		"sched_samples", "sched_p99_ms", "sched_max_ms", "process_cpu_pct",
	}

	statement := insertPerfSamples
	position := 0
	for _, col := range columns {
		idx := strings.Index(statement[position:], col)
		if idx < 0 {
			t.Fatalf("column %q missing or out of order in the perf_sample insert", col)
		}
		position += idx + len(col)
	}
}
