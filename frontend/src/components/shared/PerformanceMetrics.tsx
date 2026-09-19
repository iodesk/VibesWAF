import { Cpu, Globe, Zap, Database } from 'lucide-react'
import { usePerformanceStats, useCacheStats } from '@/hooks/useApi'
import { AsyncSection } from '@/components/dashboard/AsyncSection'
import { PerformanceSkeleton } from '@/components/dashboard/DashboardSkeleton'

export function PerformanceMetrics() {
  const statsQuery = usePerformanceStats()
  const cacheQuery = useCacheStats()
  const { data: stats } = statsQuery
  const { data: cacheStats } = cacheQuery

  const retry = () => {
    void statsQuery.refetch()
    void cacheQuery.refetch()
  }

  if (statsQuery.isLoading || cacheQuery.isLoading) return <PerformanceSkeleton />
  if (statsQuery.isError || cacheQuery.isError) return <AsyncSection error retry={retry}><div /></AsyncSection>

  const hasData = stats && stats.request_count > 0

  const fmt = (v: number) => {
    if (!hasData) return '—'
    if (v === 0) return '0'
    if (v < 1) return v.toFixed(2)
    if (v < 10) return v.toFixed(1)
    return Math.round(v).toString()
  }

  const cards = [
    { label: 'Engine', icon: Cpu, color: 'text-success', bgColor: 'bg-success/10', p50: hasData ? stats.p50_pipeline_ms : 0, p95: hasData ? stats.p95_pipeline_ms : 0, p99: hasData ? stats.p99_pipeline_ms : 0 },
    { label: 'Upstream', icon: Globe, color: 'text-primary', bgColor: 'bg-primary/10', p50: hasData ? stats.p50_upstream_ms : 0, p95: hasData ? stats.p95_upstream_ms : 0, p99: hasData ? stats.p99_upstream_ms : 0 },
    { label: 'Total', icon: Zap, color: 'text-warning', bgColor: 'bg-warning/10', p50: hasData ? stats.p50_latency_ms : 0, p95: hasData ? stats.p95_latency_ms : 0, p99: hasData ? stats.p99_latency_ms : 0 },
  ]

  return (
    <div className="grid grid-cols-1 md:grid-cols-4 gap-2">
      {cards.map((card) => {
        const Icon = card.icon
        return (
          <div key={card.label} className="border border-border rounded-lg bg-card px-3 py-2">
            <div className="flex items-center gap-1.5 mb-1.5">
              <div className={`w-4 h-4 rounded ${card.bgColor} flex items-center justify-center`}>
                <Icon className={`w-2.5 h-2.5 ${card.color}`} />
              </div>
              <span className="text-sm font-semibold text-muted-foreground">{card.label}</span>
            </div>
            <div className="flex items-center gap-3">
              <span className="text-xs text-muted-foreground">P50</span>
              <span className="text-xs font-medium font-mono text-foreground">{fmt(card.p50)}<span className="text-xs font-normal text-muted-foreground">{hasData ? 'ms' : ''}</span></span>
              <span className="text-xs text-muted-foreground">P95</span>
              <span className="text-xs font-medium font-mono text-foreground">{fmt(card.p95)}<span className="text-xs font-normal text-muted-foreground">{hasData ? 'ms' : ''}</span></span>
              <span className="text-xs text-muted-foreground">P99</span>
              <span className="text-xs font-medium font-mono text-foreground">{fmt(card.p99)}<span className="text-xs font-normal text-muted-foreground">{hasData ? 'ms' : ''}</span></span>
            </div>
          </div>
        )
      })}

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
          <span className="text-xs font-medium font-mono text-foreground">{cacheStats?.enabled ? fmt(cacheStats.avg_latency_ms) : '—'}<span className="text-xs font-normal text-muted-foreground">{cacheStats?.enabled ? 'ms' : ''}</span></span>
          <span className="text-xs text-muted-foreground">Status</span>
          <span className="text-xs font-medium font-mono text-foreground">{cacheStats?.enabled ? 'On' : 'Off'}</span>
        </div>
      </div>
    </div>
  )
}
