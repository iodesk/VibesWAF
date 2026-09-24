import { Cpu, Globe, Activity, Database } from 'lucide-react'
import { useEnginePerformance, useCacheStats } from '@/hooks/useApi'
import { AsyncSection } from '@/components/dashboard/AsyncSection'
import { PerformanceSkeleton } from '@/components/dashboard/DashboardSkeleton'

function usToMs(us: number): number {
  return us / 1000
}

export function PerformanceMetrics() {
  const engineQuery = useEnginePerformance()
  const cacheQuery = useCacheStats()
  const { data: engine } = engineQuery
  const { data: cacheStats } = cacheQuery

  const retry = () => {
    void engineQuery.refetch()
    void cacheQuery.refetch()
  }

  if (engineQuery.isLoading || cacheQuery.isLoading) return <PerformanceSkeleton />
  if (engineQuery.isError || cacheQuery.isError) return <AsyncSection error retry={retry}><div /></AsyncSection>

  const hasEngine = engine && engine.requests > 0
  const hasUpstream = engine && engine.upstream_p50_us > 0

  const fmt = (ms: number, has: boolean) => {
    if (!has) return '—'
    if (ms === 0) return '0'
    if (ms < 1) return ms.toFixed(2)
    if (ms < 10) return ms.toFixed(1)
    return Math.round(ms).toString()
  }

  const engP50 = hasEngine ? usToMs(engine.p50_us) : 0
  const engP95 = hasEngine ? usToMs(engine.p95_us) : 0
  const engP99 = hasEngine ? usToMs(engine.p99_us) : 0

  const upP50 = hasUpstream ? usToMs(engine.upstream_p50_us) : 0
  const upP95 = hasUpstream ? usToMs(engine.upstream_p95_us) : 0
  const upP99 = hasUpstream ? usToMs(engine.upstream_p99_us) : 0

  const slowPct = hasEngine
    ? ((engine.slow_requests / engine.requests) * 100)
    : 0

  return (
    <div className="grid grid-cols-1 md:grid-cols-4 gap-2">
      {/* Engine */}
      <div className="border border-border rounded-lg bg-card px-3 py-2">
        <div className="flex items-center gap-1.5 mb-1.5">
          <div className="w-4 h-4 rounded bg-success/10 flex items-center justify-center">
            <Cpu className="w-2.5 h-2.5 text-success" />
          </div>
          <span className="text-sm font-semibold text-muted-foreground">Engine</span>
        </div>
        <div className="flex items-center gap-3">
          <span className="text-xs text-muted-foreground">P50</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {fmt(engP50, !!hasEngine)}<span className="text-xs font-normal text-muted-foreground">{hasEngine ? 'ms' : ''}</span>
          </span>
          <span className="text-xs text-muted-foreground">P95</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {fmt(engP95, !!hasEngine)}<span className="text-xs font-normal text-muted-foreground">{hasEngine ? 'ms' : ''}</span>
          </span>
          <span className="text-xs text-muted-foreground">P99</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {fmt(engP99, !!hasEngine)}<span className="text-xs font-normal text-muted-foreground">{hasEngine ? 'ms' : ''}</span>
          </span>
        </div>
      </div>

      {/* Upstream */}
      <div className="border border-border rounded-lg bg-card px-3 py-2">
        <div className="flex items-center gap-1.5 mb-1.5">
          <div className="w-4 h-4 rounded bg-primary/10 flex items-center justify-center">
            <Globe className="w-2.5 h-2.5 text-primary" />
          </div>
          <span className="text-sm font-semibold text-muted-foreground">Upstream</span>
        </div>
        <div className="flex items-center gap-3">
          <span className="text-xs text-muted-foreground">P50</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {fmt(upP50, !!hasUpstream)}<span className="text-xs font-normal text-muted-foreground">{hasUpstream ? 'ms' : ''}</span>
          </span>
          <span className="text-xs text-muted-foreground">P95</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {fmt(upP95, !!hasUpstream)}<span className="text-xs font-normal text-muted-foreground">{hasUpstream ? 'ms' : ''}</span>
          </span>
          <span className="text-xs text-muted-foreground">P99</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {fmt(upP99, !!hasUpstream)}<span className="text-xs font-normal text-muted-foreground">{hasUpstream ? 'ms' : ''}</span>
          </span>
        </div>
      </div>

      {/* Requests */}
      <div className="border border-border rounded-lg bg-card px-3 py-2">
        <div className="flex items-center gap-1.5 mb-1.5">
          <div className="w-4 h-4 rounded bg-warning/10 flex items-center justify-center">
            <Activity className="w-2.5 h-2.5 text-warning" />
          </div>
          <span className="text-sm font-semibold text-muted-foreground">Requests</span>
        </div>
        <div className="flex items-center gap-3">
          <span className="text-xs text-muted-foreground">Total</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {hasEngine ? engine.requests.toLocaleString() : '—'}
          </span>
          <span className="text-xs text-muted-foreground">Slow</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {hasEngine ? `${slowPct < 0.1 && slowPct > 0 ? '<0.1' : slowPct.toFixed(1)}%` : '—'}
          </span>
        </div>
      </div>

      {/* Redis */}
      <div className="border border-border rounded-lg bg-card px-3 py-2">
        <div className="flex items-center gap-1.5 mb-1.5">
          <div className="w-4 h-4 rounded bg-violet/10 flex items-center justify-center">
            <Database className="w-2.5 h-2.5 text-violet" />
          </div>
          <span className="text-sm font-semibold text-muted-foreground">Redis</span>
          <span className={`ml-auto w-1.5 h-1.5 rounded-full ${cacheStats?.enabled ? 'bg-success' : 'bg-muted-foreground/40'}`} />
        </div>
        <div className="flex items-center gap-3">
          <span className="text-xs text-muted-foreground">Latency</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {cacheStats?.enabled ? fmt(cacheStats.avg_latency_ms, true) : '—'}
            <span className="text-xs font-normal text-muted-foreground">{cacheStats?.enabled ? 'ms' : ''}</span>
          </span>
          <span className="text-xs text-muted-foreground">Status</span>
          <span className="text-xs font-medium font-mono text-foreground">
            {cacheStats?.enabled ? 'On' : 'Off'}
          </span>
        </div>
      </div>
    </div>
  )
}
