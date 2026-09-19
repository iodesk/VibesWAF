import type { ReactNode } from 'react'

interface AsyncSectionProps {
  children: ReactNode
  loading?: boolean
  error?: boolean
  retry?: () => void
  skeleton?: ReactNode
}

export function AsyncSection({ children, loading = false, error = false, retry, skeleton }: AsyncSectionProps) {
  if (loading) return <>{skeleton}</>

  if (error) {
    return (
      <div className="flex min-h-32 flex-col items-center justify-center gap-2 rounded-lg border border-border bg-card p-4 text-center">
        <p className="text-xs font-medium text-foreground">Unable to load this section</p>
        <button className="text-xs font-medium text-primary hover:underline" onClick={retry} type="button">
          Retry
        </button>
      </div>
    )
  }

  return <>{children}</>
}
