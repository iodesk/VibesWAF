import { useQuery } from '@tanstack/react-query';
import { apiBase } from '@/lib/api-client';

export interface PerformanceStats {
  p50_latency_ms: number;
  p90_latency_ms: number;
  p95_latency_ms: number;
  p99_latency_ms: number;
  avg_latency_ms: number;
  avg_pipeline_ms: number;
  avg_upstream_ms: number;
  p50_pipeline_ms: number;
  p95_pipeline_ms: number;
  p99_pipeline_ms: number;
  p50_upstream_ms: number;
  p95_upstream_ms: number;
  p99_upstream_ms: number;
  request_count: number;
}

export function usePerformanceStats() {
  return useQuery<PerformanceStats>({
    queryKey: ['performance-stats'],
    queryFn: async () => {
      const response = await fetch(`${apiBase}/api/v1/performance/stats`, {
        credentials: 'include',
      });
      return response.json();
    },
    refetchInterval: 15000,
    staleTime: 12000,
  });
}

export interface EngineStage {
  stage: string;
  calls: number;
  avg_us: number;
  p50_us: number;
  p95_us: number;
  max_us: number;
}

export interface StageTiming {
  stage: string;
  micros: number;
}

export interface RequestSample {
  ts: string;
  host: string;
  method: string;
  path: string;
  action: string;
  engine_us: number;
  total_us: number;
  phase: string;
  stages: StageTiming[] | null;
}

export interface EnginePerformance {
  requests: number;
  slow_requests: number;
  slow_floor_us: number;
  p50_us: number;
  p95_us: number;
  p99_us: number;
  max_us: number;
  upstream_p50_us: number;
  upstream_p95_us: number;
  upstream_p99_us: number;
  upstream_max_us: number;
  stages: EngineStage[] | null;
  slow_samples: RequestSample[] | null;
}

export interface QuerySummary {
  name: string;
  source: string;
  calls: number;
  errors: number;
  hits: number;
  misses: number;
  hit_rate_pct: number;
  avg_us: number;
  p50_us: number;
  p95_us: number;
  max_us: number;
  rows_read: number;
  bytes_read: number;
  result_rows: number;
  last_seen: string;
}

export interface QuerySample {
  ts: string;
  name: string;
  source: string;
  range: string;
  app_id: string;
  duration_us: number;
  rows_read: number;
  bytes_read: number;
  result_rows: number;
  status: string;
  error: string;
}

export interface QueryPerformance {
  queries: QuerySummary[] | null;
  samples: QuerySample[] | null;
  retained: number;
}

export interface HostSample {
  ts: string;
  cpu_busy_pct: number;
  iowait_pct: number;
  load1: number;
  swap_in_pages: number;
  swap_out_pages: number;
  rss_bytes: number;
  goroutines: number;
  num_gc: number;
  gc_pause_ms: number;
  fds: number;
  uptime_s: number;
  sched_samples: number;
  sched_p99_ms: number;
  sched_max_ms: number;
  process_cpu_pct: number;
}

export interface HostPerformance {
  samples: HostSample[] | null;
}

export function useEnginePerformance() {
  return useQuery<EnginePerformance>({
    queryKey: ['performance-engine'],
    queryFn: async () => {
      const response = await fetch(`${apiBase}/api/v1/performance/engine`, {
        credentials: 'include',
      });
      return response.json();
    },
    refetchInterval: 10000,
    staleTime: 8000,
  });
}

export function useQueryPerformance() {
  return useQuery<QueryPerformance>({
    queryKey: ['performance-queries'],
    queryFn: async () => {
      const response = await fetch(`${apiBase}/api/v1/performance/queries`, {
        credentials: 'include',
      });
      return response.json();
    },
    refetchInterval: 10000,
    staleTime: 8000,
  });
}

export function useHostPerformance() {
  return useQuery<HostPerformance>({
    queryKey: ['performance-host'],
    queryFn: async () => {
      const response = await fetch(`${apiBase}/api/v1/performance/host`, {
        credentials: 'include',
      });
      return response.json();
    },
    refetchInterval: 30000,
    staleTime: 25000,
  });
}

export interface RedisOpSummary {
  op: string;
  calls: number;
  errors: number;
  timeouts: number;
  avg_us: number;
  p50_us: number;
  p95_us: number;
  max_us: number;
  last_error: string;
  last_seen: string;
}

export interface RedisOpSample {
  ts: string;
  op: string;
  duration_us: number;
  status: string;
  error: string;
}

export interface RedisPerformance {
  enabled: boolean;
  ops: RedisOpSummary[] | null;
  slow_ops: RedisOpSample[] | null;
  pool: Record<string, number> | null;
  pool_error: string;
  collected: number;
}

export function useRedisPerformance() {
  return useQuery<RedisPerformance>({
    queryKey: ['performance-redis'],
    queryFn: async () => {
      const response = await fetch(`${apiBase}/api/v1/performance/redis`, {
        credentials: 'include',
      });
      return response.json();
    },
    refetchInterval: 10000,
    staleTime: 8000,
  });
}

export interface LoggerPerformance {
  queued: number;
  capacity: number;
  dropped_entries: number;
  lost_entries: number;
  failed_batches: number;
  retried_batches: number;
  append_errors: number;
}

export function useLoggerPerformance() {
  return useQuery<LoggerPerformance>({
    queryKey: ['performance-logger'],
    queryFn: async () => {
      const response = await fetch(`${apiBase}/api/v1/performance/logger`, {
        credentials: 'include',
      });
      return response.json();
    },
    refetchInterval: 15000,
    staleTime: 12000,
  });
}

/** Clears every collected measurement so a clean window can be observed. */
export async function resetPerformance(): Promise<void> {
  await fetch(`${apiBase}/api/v1/performance/reset`, {
    method: 'POST',
    credentials: 'include',
  });
}
