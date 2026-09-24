import { render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

const captured = vi.hoisted(() => ({ charts: [] as { data: unknown; options: unknown }[] }))

vi.mock('react-chartjs-2', () => ({
  Line: (props: { data: unknown; options: unknown }) => {
    captured.charts.push(props)
    return null
  },
}))

import { ThemeProvider } from '@/contexts/ThemeContext'

import { TrafficChart, type TrafficPoint } from './TrafficChart'

const points: TrafficPoint[] = [
  { label: '00:00', allow: 120, challenge: 4, block: 2 },
  { label: '01:00', allow: 98, challenge: 1, block: 0 },
]

const visibility = { allow: true, challenge: true, block: true }

function renderChart(series: TrafficPoint[]) {
  return render(
    <ThemeProvider>
      <TrafficChart points={series} visibility={visibility} />
    </ThemeProvider>,
  )
}

function latest() {
  return captured.charts[captured.charts.length - 1]
}

describe('TrafficChart', () => {
  it('keeps data and options referentially stable across parent renders', () => {
    const { rerender } = renderChart(points)
    const first = latest()

    for (let render = 0; render < 4; render += 1) {
      rerender(
        <ThemeProvider>
          <TrafficChart points={points} visibility={visibility} />
        </ThemeProvider>,
      )
    }

    const last = latest()
    expect(captured.charts.length).toBeGreaterThanOrEqual(5)
    expect(last.data).toBe(first.data)
    expect(last.options).toBe(first.options)
  })

  it('rebuilds the series only when the range data changes', () => {
    const { rerender } = renderChart(points)
    const first = latest()

    rerender(
      <ThemeProvider>
        <TrafficChart points={[...points, { label: '02:00', allow: 5, challenge: 0, block: 1 }]} visibility={visibility} />
      </ThemeProvider>,
    )

    expect(latest().data).not.toBe(first.data)
  })

  it('grows the series from the baseline', () => {
    renderChart(points)
    const options = latest().options as {
      animation: { duration: number }
      animations: Record<string, { duration: number } | undefined>
    }

    expect(options.animations.y?.duration).toBeGreaterThan(0)
    for (const property of ['x', 'radius', 'borderWidth', 'tension', 'colors']) {
      expect(options.animations[property]?.duration).toBe(0)
    }
    expect(options.animation.duration).toBe(options.animations.y?.duration)
  })
})
