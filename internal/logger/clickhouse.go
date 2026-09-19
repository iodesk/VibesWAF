package logger

import (
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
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

type Clickhouse struct {
	ch     chan LogEntry
	stopCh chan struct{}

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
	}
}

func (c *Clickhouse) Conn() driver.Conn {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.conn
}
