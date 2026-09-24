import type { ChartOptions } from 'chart.js'

export const CHART_ANIMATION_MS = 650

const frozen = { duration: 0 }

const ease = 'easeOutCubic'

export const growFromBaseline = {
  animation: { duration: CHART_ANIMATION_MS, easing: ease },
  animations: {
    x: frozen,
    radius: frozen,
    borderWidth: frozen,
    tension: frozen,
    colors: frozen,
    y: {
      type: 'number',
      duration: CHART_ANIMATION_MS,
      easing: ease,
      from: (ctx: { chart: { chartArea: { bottom: number } } }) => ctx.chart.chartArea.bottom,
    },
  },
} as unknown as Pick<ChartOptions<'line'>, 'animation' | 'animations'>

export const chartEntryAnimation = {
  animation: { duration: CHART_ANIMATION_MS, easing: ease },
} as unknown as Pick<ChartOptions<'doughnut'>, 'animation'>
