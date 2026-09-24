import { describe, expect, it } from 'vitest'

import { CHART_ANIMATION_MS, chartEntryAnimation, growFromBaseline } from './chartAnimation'

const grow = growFromBaseline as unknown as {
  animation: { duration: number }
  animations: Record<string, { duration?: number; from?: (ctx: unknown) => number }>
}

const entry = chartEntryAnimation as unknown as { animation: { duration: number } }

describe('growFromBaseline', () => {
  it('animates the value axis only', () => {
    expect(Object.keys(grow.animations).sort()).toEqual(['borderWidth', 'colors', 'radius', 'tension', 'x', 'y'])
    for (const property of ['x', 'radius', 'borderWidth', 'tension', 'colors']) {
      expect(grow.animations[property].duration).toBe(0)
    }
    expect(grow.animations.y.duration).toBe(CHART_ANIMATION_MS)
  })

  it('starts every value at the chart baseline so the series grows upward', () => {
    expect(grow.animations.y.from?.({ chart: { chartArea: { bottom: 288 } } })).toBe(288)
  })

  it('settles inside the shared animation window', () => {
    expect(grow.animation.duration).toBe(CHART_ANIMATION_MS)
    expect(entry.animation.duration).toBe(CHART_ANIMATION_MS)
  })
})
