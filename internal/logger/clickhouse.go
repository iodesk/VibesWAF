package logger

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/iodesk/VibesWAF/internal/config"
)

type LogEntry struct {
	TS      time.Time
	EventID string

	IP   string
	Host string
	Path string
	UA   string

	Action string
	Reason string

	Status          int
	Latency         int
	PipelineLatency int
	UpstreamLatency int
	LocalLatency    int

	AppID string

	Country string
	ASN     uint32
	ASNOrg  string

	DeviceType string
	OS         string

	CacheHit bool

	PipelineTrace string
	Score         int
}

const NoScore = -1

func LocalLatency(total, pipeline, upstream time.Duration) int {
	residual := total - pipeline - upstream
	if residual < 0 {
		return 0
	}
	return int(residual.Milliseconds())
}

func logScore(score int) int32 {
	if score <= 0 {
		return NoScore
	}
	return int32(score)
}

// DeliveryStats reports what happened to the log entries this process produced.
// The buffer drops silently by design (logging must never block a request), so
// without these counters an overloaded writer looks exactly like an idle one.
type DeliveryStats struct {
	Queued         int    `json:"queued"`
	Capacity       int    `json:"capacity"`
	DroppedEntries uint64 `json:"dropped_entries"`
	LostEntries    uint64 `json:"lost_entries"`
	FailedBatches  uint64 `json:"failed_batches"`
	RetriedBatches uint64 `json:"retried_batches"`
	AppendErrors   uint64 `json:"append_errors"`
}

type Clickhouse struct {
	ch     chan LogEntry
	stopCh chan struct{}

	droppedEntries atomic.Uint64
	lostEntries    atomic.Uint64
	failedBatches  atomic.Uint64
	retriedBatches atomic.Uint64
	appendErrors   atomic.Uint64
	lastDropWarn   atomic.Int64

	mu        sync.RWMutex
	conn      driver.Conn
	connected bool

	host     string
	database string
	user     string
	password string
}

func NewClickhouse() *Clickhouse {
	c := &Clickhouse{
		ch:     make(chan LogEntry, 10000),
		stopCh: make(chan struct{}),
	}
	go c.worker()
	return c
}

func (c *Clickhouse) IsConnected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.connected && c.conn != nil
}

func (c *Clickhouse) Log(entry LogEntry) {
	select {
	case c.ch <- entry:
	default:
		dropped := c.droppedEntries.Add(1)
		warnEvery(c, "logger buffer full: dropped log entry (dropped_total=%d capacity=%d)", dropped, cap(c.ch))
	}
}

// DeliveryStats snapshots the writer counters.
func (c *Clickhouse) DeliveryStats() DeliveryStats {
	return DeliveryStats{
		Queued:         len(c.ch),
		Capacity:       cap(c.ch),
		DroppedEntries: c.droppedEntries.Load(),
		LostEntries:    c.lostEntries.Load(),
		FailedBatches:  c.failedBatches.Load(),
		RetriedBatches: c.retriedBatches.Load(),
		AppendErrors:   c.appendErrors.Load(),
	}
}

// warnEvery logs at most once a minute per writer, so an overload cannot turn
// into an unbounded log stream of its own.
func warnEvery(c *Clickhouse, format string, args ...any) {
	now := time.Now().Unix()
	last := c.lastDropWarn.Load()
	if now-last < 60 {
		return
	}
	if !c.lastDropWarn.CompareAndSwap(last, now) {
		return
	}
	config.GetAppConfig().LogWarn(format, args...)
}

func (c *Clickhouse) Conn() driver.Conn {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.conn
}
