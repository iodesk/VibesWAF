package perf

import (
	"sync"
	"time"
)

// maxUnsentHostSamples bounds the buffer that waits for a flush, so a broken
// sink can never grow memory without limit (2 hours at 10s cadence).
const maxUnsentHostSamples = 720

// hostFlushMu guards the flush goroutine state.
var hostFlushMu sync.Mutex

// SetHostSink registers where host samples are sent. The sink is called from
// the flush goroutine, never from the sampler itself.
func (c *Collector) SetHostSink(fn func([]HostSample) error) {
	c.sinkMu.Lock()
	c.sink = fn
	c.sinkMu.Unlock()
}

// lastSinkError keeps the most recent flush error for diagnostics.
func (c *Collector) recordSinkError(err error) {
	c.sinkMu.Lock()
	c.sinkErr = err
	c.lastFlush = time.Now()
	c.sinkMu.Unlock()
}

// SinkStatus reports the last flush outcome.
func (c *Collector) SinkStatus() (time.Time, error, int) {
	c.sinkMu.Lock()
	defer c.sinkMu.Unlock()
	return c.lastFlush, c.sinkErr, len(c.unsent)
}

// queueHostSample stores a sample until the next flush.
func (c *Collector) queueHostSample(s HostSample) {
	c.sinkMu.Lock()
	if len(c.unsent) >= maxUnsentHostSamples {
		// Drop the oldest sample: recent behaviour matters more.
		c.unsent = c.unsent[1:]
	}
	c.unsent = append(c.unsent, s)
	c.sinkMu.Unlock()
}

// StartHostFlush hands queued host samples to the sink every interval.
func (c *Collector) StartHostFlush(interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}

	hostFlushMu.Lock()
	if c.flushing {
		hostFlushMu.Unlock()
		return
	}
	c.flushing = true
	hostFlushMu.Unlock()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-c.stopCh:
				c.flushHost(true)
				return
			case <-ticker.C:
				c.flushHost(false)
			}
		}
	}()
}

// flushHost sends queued samples to the sink. When final is true the collector
// is shutting down and the goroutine state is not touched again.
func (c *Collector) flushHost(final bool) {
	c.sinkMu.Lock()
	if c.sink == nil || len(c.unsent) == 0 {
		c.sinkMu.Unlock()
		return
	}
	batch := c.unsent
	c.unsent = nil
	sink := c.sink
	c.sinkMu.Unlock()

	if err := sink(batch); err != nil {
		// Keep the batch for the next attempt, still bounded.
		c.sinkMu.Lock()
		merged := append(batch, c.unsent...)
		if len(merged) > maxUnsentHostSamples {
			merged = merged[len(merged)-maxUnsentHostSamples:]
		}
		c.unsent = merged
		c.sink = sink
		c.sinkErr = err
		c.lastFlush = time.Now()
		c.sinkMu.Unlock()
		return
	}

	c.recordSinkError(nil)
	if final {
		return
	}
}

// SetHostSink registers the sink on the process-wide collector.
func SetHostSink(fn func([]HostSample) error) { defaultCollector.SetHostSink(fn) }

// StartHostFlush starts the flush loop on the process-wide collector.
func StartHostFlush(d time.Duration) { defaultCollector.StartHostFlush(d) }

// SinkStatus reports the last flush outcome of the process-wide collector.
func SinkStatus() (time.Time, error, int) { return defaultCollector.SinkStatus() }

// ObserveQuery records a query observation on the process-wide collector.
func ObserveQuery(s QuerySample) { defaultCollector.ObserveQuery(s) }

// SnapshotQueries returns query telemetry of the process-wide collector.
func SnapshotQueries() QueryStats { return defaultCollector.QueryStats() }
