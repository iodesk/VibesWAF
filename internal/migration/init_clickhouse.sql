-- Wafer WAF - ClickHouse Initialization
-- Table: waf_events (request logs, analytics)

CREATE TABLE IF NOT EXISTS waf_events (
    ts             DateTime64(3) DEFAULT now64(3),
    event_id       UUID          DEFAULT generateUUIDv7(),
    ip             String        DEFAULT '',
    host           String        DEFAULT '',
    path           String        DEFAULT '',
    ua             String        DEFAULT '',
    action         String        DEFAULT '',
    reason         String        DEFAULT '',
    status         UInt16        DEFAULT 0,
    latency        UInt32        DEFAULT 0,
    pipeline_latency UInt32      DEFAULT 0,
    upstream_latency UInt32      DEFAULT 0,
    app_id         String        DEFAULT '',
    country        String        DEFAULT '',
    asn            UInt32        DEFAULT 0,
    asn_org        String        DEFAULT '',
    device_type    String        DEFAULT '',
    os             String        DEFAULT '',
    cache_hit      Bool          DEFAULT false,
    pipeline_trace String        DEFAULT '',
    score          Int32         DEFAULT -1,
    local_latency  UInt32        DEFAULT 0
) ENGINE = MergeTree()
PARTITION BY toYYYYMM(ts)
ORDER BY (ts, app_id, action)
TTL toDateTime(ts) + INTERVAL 90 DAY
SETTINGS index_granularity = 8192;

-- Migration: add latency breakdown columns
ALTER TABLE waf_events ADD COLUMN IF NOT EXISTS pipeline_latency UInt32 DEFAULT 0;
ALTER TABLE waf_events ADD COLUMN IF NOT EXISTS upstream_latency UInt32 DEFAULT 0;

-- Migration: store the risk score as its own column (-1 = request was not scored)
ALTER TABLE waf_events ADD COLUMN IF NOT EXISTS score Int32 DEFAULT -1;
ALTER TABLE waf_events ADD COLUMN IF NOT EXISTS local_latency UInt32 DEFAULT 0;

-- Migration: stable keyset pagination for request logs
ALTER TABLE waf_events ADD COLUMN IF NOT EXISTS event_id UUID DEFAULT generateUUIDv7();

-- Table: perf_sample (host and process samples collected by the WAF itself)
CREATE TABLE IF NOT EXISTS perf_sample (
    ts             DateTime64(3) DEFAULT now64(3),
    cpu_busy_pct   Float32       DEFAULT 0,
    iowait_pct     Float32       DEFAULT 0,
    load1          Float32       DEFAULT 0,
    swap_in_pages  UInt64        DEFAULT 0,
    swap_out_pages UInt64        DEFAULT 0,
    rss_bytes      UInt64        DEFAULT 0,
    goroutines     UInt32        DEFAULT 0,
    num_gc         UInt32        DEFAULT 0,
    gc_pause_ms    Float32       DEFAULT 0,
    fds            UInt32        DEFAULT 0,
    sched_samples  UInt64        DEFAULT 0,
    sched_p99_ms   Float32       DEFAULT 0,
    sched_max_ms   Float32       DEFAULT 0,
    process_cpu_pct Float32      DEFAULT 0
) ENGINE = MergeTree()
PARTITION BY toYYYYMM(ts)
ORDER BY ts
TTL toDateTime(ts) + INTERVAL 30 DAY
SETTINGS index_granularity = 8192;


-- Migration: scheduler latency and process CPU in host samples
ALTER TABLE perf_sample ADD COLUMN IF NOT EXISTS sched_samples UInt64 DEFAULT 0;
ALTER TABLE perf_sample ADD COLUMN IF NOT EXISTS sched_p99_ms Float32 DEFAULT 0;
ALTER TABLE perf_sample ADD COLUMN IF NOT EXISTS sched_max_ms Float32 DEFAULT 0;
ALTER TABLE perf_sample ADD COLUMN IF NOT EXISTS process_cpu_pct Float32 DEFAULT 0;
