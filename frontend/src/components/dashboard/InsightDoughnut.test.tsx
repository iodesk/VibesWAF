import { render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

const captured = vi.hoisted(() => ({ charts: [] as { data: unknown; options: unknown }[] }))

vi.mock('react-chartjs-2', () => ({
  Doughnut: (props: { data: unknown; options: unknown }) => {
    captured.charts.push(props)
    return null
  },
}))

import { ThemeProvider } from '@/contexts/ThemeContext'

import { InsightDoughnut } from './InsightDoughnut'

const labels = ['Desktop', 'Mobile', 'Bot']
const values = [4200, 2600, 180]

function latest() {
  return captured.charts[captured.charts.length - 1]
}

describe('InsightDoughnut', () => {
  it('keeps data and options referentially stable across parent renders', () => {
    const { rerender } = render(
      <ThemeProvider>
        <InsightDoughnut labels={labels} values={values} />
      </ThemeProvider>,
    )
    const first = latest()

    for (let render = 0; render < 3; render += 1) {
      rerender(
        <ThemeProvider>
          <InsightDoughnut labels={labels} values={values} />
        </ThemeProvider>,
      )
    }

    expect(latest().data).toBe(first.data)
    expect(latest().options).toBe(first.options)
  })

  it('rebuilds the slices when the counts change', () => {
    const { rerender } = render(
      <ThemeProvider>
        <InsightDoughnut labels={labels} values={values} />
      </ThemeProvider>,
    )
    const first = latest()

    rerender(
      <ThemeProvider>
        <InsightDoughnut labels={labels} values={[1, 2, 3]} />
      </ThemeProvider>,
    )

    expect(latest().data).not.toBe(first.data)
  })
})
