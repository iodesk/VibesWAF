import { useMemo, useState } from 'react'
import { Cpu, HardDrive, Activity, Timer, AlertTriangle, RotateCcw } from 'lucide-react'

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { AsyncSection } from '@/components/dashboard/AsyncSection'
import { CardsSkeleton } from '@/components/dashboard/DashboardSkeleton'
import {
  resetPerformance,
  useEnginePerformance,
  useHostPerformance,
  useQueryPerformance,
  useLoggerPerformance,
  useRedisPerformance,
  type HostSample,
  type RequestSample,
} from '@/hooks/useApi'

function fmtMs(micros: number): string {
  if (!micros) return '0'
  const ms = micros / 1000
  if (ms < 10) return ms.toFixed(1)
  return Math.round(ms).toString()
}

function fmtCount(value: number): string {
  return value.toLocaleString('en-US')
}

function fmtBytes(bytes: number): string {
  if (!bytes) return '0'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`
}

function fmtClock(iso: string): string {
  if (!iso) return '-'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '-'
  return date.toLocaleTimeString('en-GB', { hour12: false })
}

function actionTone(action: string): string {
  if (action === 'block') return 'bg-danger/10 text-danger'
  if (action === 'challenge') return 'bg-warning/10 text-warning'
  return 'bg-success/10 text-success'
}

function StageStrip({ sample }: { sample: RequestSample }) {
  const stages = sample.stages || []
  if (stages.length === 0) {
    return <p className="text-xs text-muted-foreground">no stage detail</p>
  }

  const slowest = Math.max(...stages.map((stage) => stage.micros), 1)

  return (
    <div className="flex flex-wrap gap-1">
      {stages.map((stage) => {
        const share = Math.round((stage.micros / slowest) * 100)
        return (
          <span
            key={stage.stage}
            title={`${stage.stage}: ${fmtMs(stage.micros)}ms`}
            className={`inline-flex items-center gap-1 rounded-md border border-border px-1.5 py-0.5 text-xs font-mono ${
              share >= 60 ? 'bg-warning/10 text-warning' : 'bg-muted/40 text-muted-foreground'
            }`}
          >
            {stage.stage}
            <span className="font-medium text-foreground">{fmtMs(stage.micros)}ms</span>
          </span>
        )
      })}
    </div>
  )
}

function StatTile({ icon: Icon, label, value, sub, tone }: {
  icon: typeof Cpu
  label: string
  value: string
  sub?: string
  tone: string
}) {
  return (
    <div className="rounded-lg border border-border bg-card px-3 py-2">
      <div className="mb-1.5 flex items-center gap-1.5">
        <div className={`flex h-4 w-4 items-center justify-center rounded ${tone}`}>
          <Icon className="h-2.5 w-2.5" />
        </div>
        <span className="text-sm font-semibold text-muted-foreground">{label}</span>
      </div>
      <div className="flex items-baseline gap-2">
        <span className="font-mono text-sm font-medium text-foreground">{value}</span>
        {sub ? <span className="text-xs text-muted-foreground">{sub}</span> : null}
      </div>
    </div>
  )
}

function HostTimeline({ samples }: { samples: HostSample[] }) {
  if (samples.length === 0) {
    return <p className="text-xs text-muted-foreground">No host samples yet.</p>
  }

  const peak = Math.max(...samples.map((sample) => sample.cpu_busy_pct), 100)

  return (
    <div className="flex h-16 items-end gap-0.5">
      {samples.map((sample) => (
        <div
          key={sample.ts}
          title={`${fmtClock(sample.ts)} · cpu ${sample.cpu_busy_pct.toFixed(1)}% · iowait ${sample.iowait_pct.toFixed(1)}% · gc ${sample.gc_pause_ms.toFixed(2)}ms · load ${sample.load1.toFixed(2)}`}
          className={`min-w-0.5 flex-1 rounded-sm ${sample.cpu_busy_pct > 70 ? 'bg-danger/70' : sample.cpu_busy_pct > 40 ? 'bg-warning/70' : 'bg-primary/50'}`}
          style={{ height: `${Math.max(4, (sample.cpu_busy_pct / peak) * 100)}%` }}
        />
      ))}
    </div>
  )
}

export default function Performance() {
  const engineQuery = useEnginePerformance()
  const queryQuery = useQueryPerformance()
  const redisQuery = useRedisPerformance()
  const loggerQuery = useLoggerPerformance()
  const hostQuery = useHostPerformance()
  const [resetting, setResetting] = useState(false)

  const engine = engineQuery.data
  const queries = queryQuery.data
  const redis = redisQuery.data
  const loggerStats = loggerQuery.data
  const host = hostQuery.data

  const handleReset = async () => {
    setResetting(true)
    try {
      await resetPerformance()
      await Promise.all([engineQuery.refetch(), queryQuery.refetch(), redisQuery.refetch()])
    } finally {
      setResetting(false)
    }
  }

  const stages = useMemo(
    () => (engine?.stages || []).slice(0, 16),
    [engine],
  )
  const slowSamples = useMemo(
    () => (engine?.slow_samples || []).slice(0, 12),
    [engine],
  )
  const queryRows = useMemo(
    () => (queries?.queries || []).slice(0, 12),
    [queries],
  )
  const redisOps = useMemo(() => (redis?.ops || []).slice(0, 12), [redis])
  const redisSlowOps = useMemo(() => (redis?.slow_ops || []).slice(0, 8), [redis])
  const hostSamples = host?.samples || []
  const latestHost = hostSamples.length > 0 ? hostSamples[hostSamples.length - 1] : undefined

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-sm font-semibold text-foreground">Performance</h1>
          <p className="text-xs text-muted-foreground">
            Measurement only: pipeline stage timings, query telemetry and host samples. Collecting never changes a decision.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Badge variant="outline" className="w-fit text-xs">
            sampled ≥ {fmtMs(engine?.slow_floor_us || 0)}ms engine
          </Badge>
          <button
            type="button"
            onClick={() => void handleReset()}
            disabled={resetting}
            className="inline-flex items-center gap-1.5 rounded-md border border-border px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground disabled:opacity-50"
          >
            <RotateCcw className="h-3 w-3" />
            {resetting ? 'resetting' : 'reset window'}
          </button>
        </div>
      </div>

      <AsyncSection
        loading={engineQuery.isLoading}
        error={engineQuery.isError}
        retry={() => void engineQuery.refetch()}
        skeleton={<CardsSkeleton count={4} height="h-16" />}
      >
        <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
          <StatTile
            icon={Cpu}
            label="Engine P50"
            value={`${fmtMs(engine?.p50_us || 0)}ms`}
            sub={`P95 ${fmtMs(engine?.p95_us || 0)}ms`}
            tone="bg-success/10 text-success"
          />
          <StatTile
            icon={Timer}
            label="Engine P99"
            value={`${fmtMs(engine?.p99_us || 0)}ms`}
            sub={`max ${fmtMs(engine?.max_us || 0)}ms`}
            tone="bg-warning/10 text-warning"
          />
          <StatTile
            icon={Activity}
            label="Slow requests"
            value={fmtCount(engine?.slow_requests || 0)}
            sub={`of ${fmtCount(engine?.requests || 0)}`}
            tone="bg-primary/10 text-primary"
          />
          <StatTile
            icon={HardDrive}
            label="Host samples"
            value={fmtCount(hostSamples.length)}
            sub={latestHost ? `cpu ${latestHost.cpu_busy_pct.toFixed(1)}%` : 'collecting'}
            tone="bg-violet/10 text-violet"
          />
        </div>
      </AsyncSection>

      <Card>
        <CardHeader className="border-b border-border px-5 py-4">
          <CardTitle className="text-sm font-semibold text-foreground">Pipeline stages</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            Every stage is timed from outside the handler — the handler itself is untouched.
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          <AsyncSection
            loading={engineQuery.isLoading}
            error={engineQuery.isError}
            retry={() => void engineQuery.refetch()}
            skeleton={<CardsSkeleton count={1} height="h-40" />}
          >
            {stages.length === 0 ? (
              <p className="px-5 py-4 text-xs text-muted-foreground">No stages measured yet.</p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="text-xs">Stage</TableHead>
                    <TableHead className="text-xs">Calls</TableHead>
                    <TableHead className="text-xs">Avg</TableHead>
                    <TableHead className="text-xs">P50</TableHead>
                    <TableHead className="text-xs">P95</TableHead>
                    <TableHead className="text-xs">Max</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {stages.map((stage) => (
                    <TableRow key={stage.stage}>
                      <TableCell className="px-4 text-xs font-medium text-foreground">{stage.stage}</TableCell>
                      <TableCell className="px-4 font-mono text-xs text-muted-foreground">{fmtCount(stage.calls)}</TableCell>
                      <TableCell className="px-4 font-mono text-xs text-muted-foreground">{fmtMs(stage.avg_us)}ms</TableCell>
                      <TableCell className="px-4 font-mono text-xs text-foreground">{fmtMs(stage.p50_us)}ms</TableCell>
                      <TableCell className={`px-4 font-mono text-xs ${stage.p95_us >= 5000 ? 'text-warning' : 'text-foreground'}`}>
                        {fmtMs(stage.p95_us)}ms
                      </TableCell>
                      <TableCell className="px-4 font-mono text-xs text-muted-foreground">{fmtMs(stage.max_us)}ms</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </AsyncSection>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="border-b border-border px-5 py-4">
          <CardTitle className="text-sm font-semibold text-foreground">Slow request breakdown</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            Requests whose engine time crossed the threshold, with the per-stage cost that made them slow.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3 px-5 py-4">
          <AsyncSection
            loading={engineQuery.isLoading}
            error={engineQuery.isError}
            retry={() => void engineQuery.refetch()}
            skeleton={<CardsSkeleton count={1} height="h-40" />}
          >
            {slowSamples.length === 0 ? (
              <p className="text-xs text-muted-foreground">Nothing slow recorded since the last restart.</p>
            ) : (
              slowSamples.map((sample) => (
                <div key={`${sample.ts}-${sample.path}`} className="space-y-1.5 border-b border-border pb-3 last:border-0 last:pb-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-xs text-muted-foreground">{fmtClock(sample.ts)}</span>
                    <Badge variant="outline" className={`text-xs ${actionTone(sample.action)}`}>
                      {sample.action || 'allow'}
                    </Badge>
                    <span className="truncate font-mono text-xs text-foreground">
                      {sample.host}
                      {sample.path}
                    </span>
                    <span className="ml-auto font-mono text-xs font-medium text-warning">{fmtMs(sample.engine_us)}ms engine</span>
                    <span className="font-mono text-xs text-muted-foreground">{fmtMs(sample.total_us)}ms total</span>
                  </div>
                  <StageStrip sample={sample} />
                </div>
              ))
            )}
          </AsyncSection>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="border-b border-border px-5 py-4">
          <CardTitle className="text-sm font-semibold text-foreground">Query telemetry</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            ClickHouse queries and decision-cache lookups made by the dashboard API.
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          <AsyncSection
            loading={queryQuery.isLoading}
            error={queryQuery.isError}
            retry={() => void queryQuery.refetch()}
            skeleton={<CardsSkeleton count={1} height="h-40" />}
          >
            {queryRows.length === 0 ? (
              <p className="px-5 py-4 text-xs text-muted-foreground">No queries observed yet.</p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="text-xs">Name</TableHead>
                    <TableHead className="text-xs">Calls</TableHead>
                    <TableHead className="text-xs">Hit rate</TableHead>
                    <TableHead className="text-xs">P50</TableHead>
                    <TableHead className="text-xs">P95</TableHead>
                    <TableHead className="text-xs">Read</TableHead>
                    <TableHead className="text-xs">Errors</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {queryRows.map((row) => (
                    <TableRow key={row.name}>
                      <TableCell className="px-4 text-xs font-medium text-foreground">{row.name}</TableCell>
                      <TableCell className="px-4 font-mono text-xs text-muted-foreground">{fmtCount(row.calls)}</TableCell>
                      <TableCell className="px-4 font-mono text-xs text-muted-foreground">
                        {row.hits + row.misses > 0 ? `${row.hit_rate_pct.toFixed(0)}%` : '-'}
                      </TableCell>
                      <TableCell className="px-4 font-mono text-xs text-foreground">{fmtMs(row.p50_us)}ms</TableCell>
                      <TableCell className={`px-4 font-mono text-xs ${row.p95_us >= 500000 ? 'text-warning' : 'text-foreground'}`}>
                        {fmtMs(row.p95_us)}ms
                      </TableCell>
                      <TableCell className="px-4 font-mono text-xs text-muted-foreground">
                        {row.rows_read > 0 ? `${fmtCount(row.rows_read)} rows` : fmtBytes(row.bytes_read)}
                      </TableCell>
                      <TableCell className="px-4 font-mono text-xs">
                        {row.errors > 0 ? (
                          <span className="text-danger">{fmtCount(row.errors)}</span>
                        ) : (
                          <span className="text-muted-foreground">0</span>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </AsyncSection>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="border-b border-border px-5 py-4">
          <CardTitle className="text-sm font-semibold text-foreground">Redis</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            Client-side cost of every Redis command (decision cache, trust counters, sessions) plus the connection pool. Server-side command cost is microseconds, so anything above that is wait time.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4 p-0">
          <AsyncSection
            loading={redisQuery.isLoading}
            error={redisQuery.isError}
            retry={() => void redisQuery.refetch()}
            skeleton={<CardsSkeleton count={1} height="h-40" />}
          >
            {redisOps.length === 0 ? (
              <p className="px-5 py-4 text-xs text-muted-foreground">No Redis commands observed yet.</p>
            ) : (
              <>
                <div className="grid grid-cols-2 gap-3 px-5 py-4 lg:grid-cols-4">
                  <div>
                    <p className="text-xs text-muted-foreground">Status</p>
                    <p className="font-mono text-sm text-foreground">{redis?.enabled ? 'On' : 'Off'}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Pool conns (total / idle / stale)</p>
                    <p className="font-mono text-sm text-foreground">
                      {redis?.pool?.total_conns ?? 0} / {redis?.pool?.idle_conns ?? 0} / {redis?.pool?.stale_conns ?? 0}
                    </p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Pool timeouts</p>
                    <p className="font-mono text-sm text-foreground">{redis?.pool?.timeouts ?? 0}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Commands observed</p>
                    <p className="font-mono text-sm text-foreground">{fmtCount(redis?.ops?.reduce((sum, op) => sum + op.calls, 0) || 0)}</p>
                  </div>
                </div>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="text-xs">Command</TableHead>
                      <TableHead className="text-xs">Calls</TableHead>
                      <TableHead className="text-xs">P50</TableHead>
                      <TableHead className="text-xs">P95</TableHead>
                      <TableHead className="text-xs">Max</TableHead>
                      <TableHead className="text-xs">Timeouts</TableHead>
                      <TableHead className="text-xs">Errors</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {redisOps.map((op) => (
                      <TableRow key={op.op}>
                        <TableCell className="px-4 font-mono text-xs text-foreground">{op.op}</TableCell>
                        <TableCell className="px-4 font-mono text-xs text-muted-foreground">{fmtCount(op.calls)}</TableCell>
                        <TableCell className="px-4 font-mono text-xs text-foreground">{fmtMs(op.p50_us)}ms</TableCell>
                        <TableCell className={`px-4 font-mono text-xs ${op.p95_us >= 5000 ? 'text-warning' : 'text-foreground'}`}>
                          {fmtMs(op.p95_us)}ms
                        </TableCell>
                        <TableCell className={`px-4 font-mono text-xs ${op.max_us >= 20000 ? 'text-danger' : 'text-muted-foreground'}`}>
                          {fmtMs(op.max_us)}ms
                        </TableCell>
                        <TableCell className="px-4 font-mono text-xs">
                          {op.timeouts > 0 ? <span className="text-danger">{fmtCount(op.timeouts)}</span> : <span className="text-muted-foreground">0</span>}
                        </TableCell>
                        <TableCell className="px-4 font-mono text-xs">
                          {op.errors > 0 ? <span className="text-danger">{fmtCount(op.errors)}</span> : <span className="text-muted-foreground">0</span>}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
                {redisSlowOps.length > 0 ? (
                  <div className="space-y-1 border-t border-border px-5 py-3">
                    <p className="text-xs font-medium text-foreground">Slowest commands (≥ 2ms)</p>
                    {redisSlowOps.map((op) => (
                      <p key={`${op.ts}-${op.op}-${op.duration_us}`} className="font-mono text-xs text-muted-foreground">
                        {fmtClock(op.ts)} · <span className="text-foreground">{op.op}</span> {fmtMs(op.duration_us)}ms
                        {op.status !== 'ok' ? <span className="text-danger"> · {op.status}</span> : null}
                        {op.error ? <span className="text-danger"> · {op.error}</span> : null}
                      </p>
                    ))}
                  </div>
                ) : null}
              </>
            )}
          </AsyncSection>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="border-b border-border px-5 py-4">
          <CardTitle className="text-sm font-semibold text-foreground">Log delivery</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            The ClickHouse writer is a bounded buffer drained in batches. It drops entries instead of blocking a request, so these counters are the only proof that every request reached the database.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4 px-5 py-4">
          <AsyncSection
            loading={loggerQuery.isLoading}
            error={loggerQuery.isError}
            retry={() => void loggerQuery.refetch()}
            skeleton={<CardsSkeleton count={1} height="h-24" />}
          >
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              <div>
                <p className="text-xs text-muted-foreground">Buffer queued / capacity</p>
                <p className="font-mono text-sm text-foreground">
                  {fmtCount(loggerStats?.queued ?? 0)} / {fmtCount(loggerStats?.capacity ?? 0)}
                </p>
              </div>
              <div>
                <p className="text-xs text-muted-foreground">Dropped entries (buffer full)</p>
                <p className={`font-mono text-sm ${(loggerStats?.dropped_entries ?? 0) > 0 ? 'text-danger' : 'text-foreground'}`}>
                  {fmtCount(loggerStats?.dropped_entries ?? 0)}
                </p>
              </div>
              <div>
                <p className="text-xs text-muted-foreground">Lost entries (failed twice)</p>
                <p className={`font-mono text-sm ${(loggerStats?.lost_entries ?? 0) > 0 ? 'text-danger' : 'text-foreground'}`}>
                  {fmtCount(loggerStats?.lost_entries ?? 0)}
                </p>
              </div>
              <div>
                <p className="text-xs text-muted-foreground">Batches failed / retried</p>
                <p className="font-mono text-sm text-foreground">
                  {fmtCount(loggerStats?.failed_batches ?? 0)} / {fmtCount(loggerStats?.retried_batches ?? 0)}
                </p>
              </div>
            </div>
            {(loggerStats?.append_errors ?? 0) > 0 ? (
              <p className="text-xs text-danger">Append errors: {fmtCount(loggerStats?.append_errors ?? 0)}</p>
            ) : null}
          </AsyncSection>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="border-b border-border px-5 py-4">
          <CardTitle className="text-sm font-semibold text-foreground">Host and process</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            Sampled every 10s from /proc and the Go runtime. This is where stalls outside the pipeline show up.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4 px-5 py-4">
          <AsyncSection
            loading={hostQuery.isLoading}
            error={hostQuery.isError}
            retry={() => void hostQuery.refetch()}
            skeleton={<CardsSkeleton count={1} height="h-24" />}
          >
            {latestHost ? (
              <>
                <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                  <div>
                    <p className="text-xs text-muted-foreground">CPU busy (machine)</p>
                    <p className="font-mono text-sm text-foreground">{latestHost.cpu_busy_pct.toFixed(1)}%</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">CPU this process</p>
                    <p className={`font-mono text-sm ${latestHost.process_cpu_pct >= 50 ? 'text-warning' : 'text-foreground'}`}>
                      {latestHost.process_cpu_pct.toFixed(1)}%
                    </p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">iowait</p>
                    <p className="font-mono text-sm text-foreground">{latestHost.iowait_pct.toFixed(2)}%</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Load 1m</p>
                    <p className="font-mono text-sm text-foreground">{latestHost.load1.toFixed(2)}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Swap in / out</p>
                    <p className="font-mono text-sm text-foreground">
                      {fmtCount(latestHost.swap_in_pages)} / {fmtCount(latestHost.swap_out_pages)}
                    </p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">RSS</p>
                    <p className="font-mono text-sm text-foreground">{fmtBytes(latestHost.rss_bytes)}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Goroutines</p>
                    <p className="font-mono text-sm text-foreground">{fmtCount(latestHost.goroutines)}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">GC pause (avg)</p>
                    <p className="font-mono text-sm text-foreground">{latestHost.gc_pause_ms.toFixed(2)}ms</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Scheduler latency p99</p>
                    <p className={`font-mono text-sm ${latestHost.sched_p99_ms >= 5 ? 'text-warning' : 'text-foreground'}`}>
                      {latestHost.sched_p99_ms.toFixed(2)}ms
                    </p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Scheduler latency max</p>
                    <p className="font-mono text-sm text-foreground">{latestHost.sched_max_ms.toFixed(2)}ms</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">Open fds</p>
                    <p className="font-mono text-sm text-foreground">{fmtCount(latestHost.fds)}</p>
                  </div>
                </div>
                <div>
                  <div className="mb-1 flex items-center justify-between">
                    <p className="text-xs text-muted-foreground">CPU busy across retained samples</p>
                    <p className="text-xs text-muted-foreground">
                      {hostSamples.length} samples · uptime {Math.round(latestHost.uptime_s / 60)}m
                    </p>
                  </div>
                  <HostTimeline samples={hostSamples} />
                </div>
              </>
            ) : (
              <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <AlertTriangle className="h-3 w-3" />
                No host samples yet.
              </p>
            )}
          </AsyncSection>
        </CardContent>
      </Card>
    </div>
  )
}
