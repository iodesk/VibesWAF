package logger

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/iodesk/VibesWAF/internal/config"
	"github.com/iodesk/VibesWAF/internal/migration"
)

// reconnectInterval is the retry cadence while ClickHouse is down.
const reconnectInterval = 5 * time.Second

func (c *Clickhouse) worker() {
	batch := make([]LogEntry, 0, 1000)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	retryTicker := time.NewTicker(reconnectInterval)
	defer retryTicker.Stop()

	for {
		select {
		case <-c.stopCh:
			// Drain remaining entries before exit
			for {
				select {
				case entry := <-c.ch:
					batch = append(batch, entry)
				default:
					if len(batch) > 0 {
						c.flush(batch)
					}
					return
				}
			}

		case entry := <-c.ch:
			batch = append(batch, entry)
			if len(batch) >= 1000 {
				c.flush(batch)
				batch = batch[:0]
			}

		case <-retryTicker.C:
			c.reconnectIfNeeded()

		case <-ticker.C:
			if len(batch) > 0 {
				c.flush(batch)
				batch = batch[:0]
			}
		}
	}
}

// reconnectIfNeeded re-establishes the ClickHouse connection when down.
// Called only from the worker goroutine.
func (c *Clickhouse) reconnectIfNeeded() {
	c.mu.Lock()
	if c.connected && c.conn != nil {
		c.mu.Unlock()
		return
	}
	if c.host == "" {
		c.mu.Unlock()
		return
	}
	closed := c.conn
	c.conn = nil
	c.mu.Unlock()

	if closed != nil {
		_ = closed.Close()
	}

	conn, err := c.open()
	if err != nil {
		config.GetAppConfig().LogWarn("[ClickHouse] reconnect failed: %v", err)
		return
	}

	c.mu.Lock()
	c.conn = conn
	c.connected = true
	c.mu.Unlock()
	config.GetAppConfig().LogInfo("[ClickHouse] Reconnected successfully")

	// Migration is idempotent (CREATE IF NOT EXISTS / ADD IF NOT EXISTS).
	appCfg := config.GetAppConfig()
	if err := migration.RunClickhouse(conn); err != nil {
		appCfg.LogWarn("[ClickHouse] Re-migration failed: %v", err)
	} else {
		appCfg.LogInfo("[ClickHouse] Migration re-check ok")
	}
}

func eventID(value string) uuid.UUID {
	if id, err := uuid.Parse(value); err == nil {
		return id
	}
	return uuid.Must(uuid.NewV7())
}

const insertWafEvents = `INSERT INTO waf_events (
		ts, event_id, ip, host, path, ua, action, reason, status,
		latency, pipeline_latency, upstream_latency,
		app_id, country, asn, asn_org, device_type, os, cache_hit, pipeline_trace, score,
		local_latency
	)`

func (c *Clickhouse) flush(batch []LogEntry) {
	appCfg := config.GetAppConfig()
	appCfg.LogDebug("[ClickHouse] Flushing batch of %d entries", len(batch))

	if err := c.sendBatch(context.Background(), batch); err != nil {
		// One reconnect and one retry: a lost batch is data the WAF can never
		// report again, so it is worth a second attempt before giving up.
		c.failedBatches.Add(1)
		c.markDisconnected()
		c.reconnectIfNeeded()

		if retryErr := c.sendBatch(context.Background(), batch); retryErr != nil {
			c.lostEntries.Add(uint64(len(batch)))
			appCfg.LogError("[ClickHouse] batch of %d entries lost after retry: %v", len(batch), retryErr)
			return
		}
		c.retriedBatches.Add(1)
		appCfg.LogWarn("[ClickHouse] batch of %d entries delivered after reconnect", len(batch))
		return
	}

	appCfg.LogDebug("[ClickHouse] Successfully flushed %d entries", len(batch))
}

// sendBatch prepares, fills and sends one batch. It never masks an error: the
// caller decides whether to retry and how to account for the outcome.
func (c *Clickhouse) sendBatch(ctx context.Context, batch []LogEntry) error {
	c.mu.RLock()
	if !c.connected || c.conn == nil {
		c.mu.RUnlock()
		return fmt.Errorf("clickhouse not connected")
	}
	conn := c.conn
	c.mu.RUnlock()

	appCfg := config.GetAppConfig()
	b, err := conn.PrepareBatch(ctx, insertWafEvents)
	if err != nil {
		appCfg.LogError("[ClickHouse] prepare batch error: %v", err)
		return err
	}

	for _, entry := range batch {
		err = b.Append(
			entry.TS,
			eventID(entry.EventID),
			entry.IP,
			entry.Host,
			entry.Path,
			entry.UA,
			entry.Action,
			entry.Reason,
			entry.Status,
			entry.Latency,
			entry.PipelineLatency,
			entry.UpstreamLatency,
			entry.AppID,
			entry.Country,
			entry.ASN,
			entry.ASNOrg,
			entry.DeviceType,
			entry.OS,
			entry.CacheHit,
			entry.PipelineTrace,
			logScore(entry.Score),
			entry.LocalLatency,
		)
		if err != nil {
			c.appendErrors.Add(1)
			appCfg.LogError("[ClickHouse] append error: %v", err)
			continue
		}
	}

	return b.Send()
}

func (c *Clickhouse) markDisconnected() {
	c.mu.Lock()
	c.connected = false
	c.mu.Unlock()
}

func (c *Clickhouse) Connect(host, database, user, password string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.host = host
	c.database = database
	c.user = user
	c.password = password

	conn, err := c.open()
	if err != nil {
		return err
	}
	c.conn = conn
	c.connected = true
	config.GetAppConfig().LogInfo("[ClickHouse] Connected successfully")
	return nil
}

const chMaxMemoryUsage = 536870912

// open dials and pings a new ClickHouse connection. Does not touch c.conn.
func (c *Clickhouse) open() (driver.Conn, error) {
	conn, err := clickhouse.Open(chOptions(c.host, c.database, c.user, c.password))

	if err != nil {
		return nil, fmt.Errorf("clickhouse connect error: %w", err)
	}

	if err := conn.Ping(context.Background()); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("clickhouse ping error: %w", err)
	}

	return conn, nil
}

func chOptions(host, database, user, password string) *clickhouse.Options {
	return &clickhouse.Options{
		Addr: []string{host},
		Auth: clickhouse.Auth{
			Database: database,
			Username: user,
			Password: password,
		},
		Settings: clickhouse.Settings{
			"max_execution_time": 60,
			"max_memory_usage":   chMaxMemoryUsage,
		},
		DialTimeout:     5 * time.Second,
		MaxOpenConns:    10,
		MaxIdleConns:    5,
		ConnMaxLifetime: 10 * time.Minute,
		Compression: &clickhouse.Compression{
			Method: clickhouse.CompressionLZ4,
		},
	}
}

func (c *Clickhouse) Close() error {
	select {
	case <-c.stopCh:
	default:
		close(c.stopCh)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
