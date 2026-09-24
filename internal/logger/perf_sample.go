package logger

import (
	"context"
	"fmt"

	"github.com/iodesk/VibesWAF/internal/perf"
)

const insertPerfSamples = `INSERT INTO perf_sample (
		ts, cpu_busy_pct, iowait_pct, load1, swap_in_pages, swap_out_pages,
		rss_bytes, goroutines, num_gc, gc_pause_ms, fds,
		sched_samples, sched_p99_ms, sched_max_ms, process_cpu_pct
	)`

// InsertPerfSamples writes collected host samples to ClickHouse. It is called
// from the perf flush goroutine, never from the request path.
func (c *Clickhouse) InsertPerfSamples(ctx context.Context, samples []perf.HostSample) error {
	if len(samples) == 0 {
		return nil
	}

	c.mu.RLock()
	connected := c.connected
	conn := c.conn
	c.mu.RUnlock()

	if !connected || conn == nil {
		return fmt.Errorf("clickhouse not connected")
	}

	batch, err := conn.PrepareBatch(ctx, insertPerfSamples)
	if err != nil {
		return fmt.Errorf("prepare perf_sample batch: %w", err)
	}

	for _, s := range samples {
		if err := batch.Append(
			s.TS,
			float32(s.CPUBusyPct),
			float32(s.IOWaitPct),
			float32(s.Load1),
			s.SwapInPage,
			s.SwapOutPage,
			s.RSSBytes,
			uint32(s.Goroutines),
			s.NumGC,
			float32(s.GCPauseMS),
			uint32(s.FDs),
			s.SchedSamples,
			float32(s.SchedP99MS),
			float32(s.SchedMaxMS),
			float32(s.ProcessCPUPct),
		); err != nil {
			return fmt.Errorf("append perf_sample: %w", err)
		}
	}

	if err := batch.Send(); err != nil {
		return fmt.Errorf("send perf_sample batch: %w", err)
	}
	return nil
}
