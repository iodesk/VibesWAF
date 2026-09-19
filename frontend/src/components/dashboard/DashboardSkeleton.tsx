function PulseLine({ className }: { className: string }) {
  return <div className={`${className} rounded bg-muted animate-pulse`} />
}

export function PerformanceSkeleton() {
  return (
    <div className="grid grid-cols-1 md:grid-cols-4 gap-2">
      {Array.from({ length: 4 }).map((_, index) => (
        <div key={index} className="rounded-lg border border-border bg-card px-3 py-2 space-y-2">
          <PulseLine className="h-3 w-16" />
          <PulseLine className="h-3 w-full" />
        </div>
      ))}
    </div>
  )
}

export function StatsSkeleton() {
  return (
    <div className="grid grid-cols-2 lg:grid-cols-5 gap-4">
      {Array.from({ length: 5 }).map((_, index) => (
        <div key={index} className="border border-border rounded-lg p-4 space-y-3">
          <PulseLine className="w-8 h-8" />
          <PulseLine className="h-3 w-20" />
          <PulseLine className="h-6 w-14" />
        </div>
      ))}
    </div>
  )
}

export function TrafficSkeleton() {
  return (
    <div className="border border-border rounded-lg">
      <div className="p-5 border-b border-border">
        <PulseLine className="h-4 w-32" />
      </div>
      <div className="p-6 h-72 bg-muted/20 animate-pulse" />
    </div>
  )
}

export function CardsSkeleton({ count = 3, height = 'h-48' }: { count?: number; height?: string }) {
  return (
    <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
      {Array.from({ length: count }).map((_, index) => (
        <div key={index} className={`rounded-lg border border-border bg-card p-4 ${height}`}>
          <div className="space-y-3">
            <PulseLine className="h-4 w-28" />
            <PulseLine className="h-3 w-full" />
            <PulseLine className="h-3 w-4/5" />
            <PulseLine className="h-3 w-3/5" />
          </div>
        </div>
      ))}
    </div>
  )
}

export function GeographySkeleton() {
  return (
    <div className="rounded-lg border border-border bg-card p-4">
      <PulseLine className="h-4 w-28" />
      <div className="mt-4 grid min-h-90 grid-cols-1 gap-4 lg:grid-cols-3">
        <div className="lg:col-span-2 rounded-lg bg-muted/30 animate-pulse" />
        <div className="rounded-lg border border-border bg-muted/20 animate-pulse" />
      </div>
    </div>
  )
}

export function DashboardSkeleton() {
  return (
    <div className="space-y-6 animate-in">
      <div className="flex items-center justify-between">
        <div className="space-y-1.5">
          <div className="h-5 w-40 bg-muted rounded animate-pulse" />
          <div className="h-3.5 w-56 bg-muted/60 rounded animate-pulse" />
        </div>
        <div className="h-8 w-28 bg-muted/60 rounded-lg animate-pulse" />
      </div>
      <div className="h-10 w-full bg-muted/40 rounded-lg animate-pulse" />
      <div className="grid grid-cols-2 lg:grid-cols-5 gap-4">
        {Array.from({ length: 5 }).map((_, i) => (
          <div key={i} className="border border-border rounded-lg p-4 space-y-3">
            <div className="w-8 h-8 bg-muted rounded-lg animate-pulse" />
            <div className="h-3 w-20 bg-muted/60 rounded animate-pulse" />
            <div className="h-6 w-14 bg-muted rounded animate-pulse" />
          </div>
        ))}
      </div>
      <div className="border border-border rounded-lg">
        <div className="p-5 border-b border-border">
          <div className="h-4 w-32 bg-muted rounded animate-pulse" />
        </div>
        <div className="p-6 h-72 bg-muted/20 animate-pulse" />
      </div>
    </div>
  )
}
