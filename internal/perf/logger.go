package perf

import "sync"

// LoggerStats is a snapshot of the ClickHouse log writer counters. The writer
// drops entries rather than blocking a request, so these counters are the only
// way to see that data was lost.
type LoggerStats struct {
	Queued         int    `json:"queued"`
	Capacity       int    `json:"capacity"`
	DroppedEntries uint64 `json:"dropped_entries"`
	LostEntries    uint64 `json:"lost_entries"`
	FailedBatches  uint64 `json:"failed_batches"`
	RetriedBatches uint64 `json:"retried_batches"`
	AppendErrors   uint64 `json:"append_errors"`
}

var (
	loggerStatsMu       sync.RWMutex
	loggerStatsProvider func() LoggerStats
)

// SetLoggerStatsProvider registers the function that reports the log writer
// counters, keeping the telemetry package free of a logger dependency.
func SetLoggerStatsProvider(fn func() LoggerStats) {
	loggerStatsMu.Lock()
	loggerStatsProvider = fn
	loggerStatsMu.Unlock()
}

// LoggerSnapshot returns the current log writer counters.
func LoggerSnapshot() LoggerStats {
	loggerStatsMu.RLock()
	provider := loggerStatsProvider
	loggerStatsMu.RUnlock()

	if provider == nil {
		return LoggerStats{}
	}
	return provider()
}
