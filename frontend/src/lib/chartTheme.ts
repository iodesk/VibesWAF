import { useEffect, useState } from 'react'

import { useTheme } from '@/contexts/ThemeContext'

export interface ChartTheme {
  grid: string
  text: string
  tooltipBg: string
  tooltipBorder: string
  tooltipTitle: string
  tooltipBody: string
  doughnutBorder: string
  series: string[]
  doughnut: string[]
  bars: {
    ipReputation: string
    botDetection: string
    wafAnomaly: string
    protocolAnomaly: string
  }
  scoreBand: {
    critical: string
    warning: string
    success: string
  }
  map: {
    land: string
    stroke: string
    heat: (intensity: number) => string
  }
}

// Nama token ditulis literal supaya ikut dipertahankan oleh Tailwind (var yang tidak
// terlihat dipakai akan dibuang dari build). Tambah seri = tambah baris di sini + token di index.css.
const SERIES_TOKENS = [
  '--color-chart-series-1',
  '--color-chart-series-2',
  '--color-chart-series-3',
  '--color-chart-series-4',
  '--color-chart-series-5',
  '--color-chart-series-6',
  '--color-chart-series-7',
  '--color-chart-series-8',
]

function cssValue(name: string): string {
  if (typeof window === 'undefined') {
    return ''
  }
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

function cssNumber(name: string, fallback: number): number {
  const value = parseFloat(cssValue(name))
  return Number.isFinite(value) ? value : fallback
}

export function withAlpha(color: string, alpha: number): string {
  const clamped = Math.max(0, Math.min(1, alpha))
  if (!color) {
    return color
  }

  const hsl = color.match(/^hsl\(\s*([\d.]+)\s+([\d.]+)%\s+([\d.]+)%/)
  if (hsl) {
    return `hsl(${hsl[1]} ${hsl[2]}% ${hsl[3]}% / ${clamped})`
  }

  const rgb = color.match(/^rgba?\(\s*([\d.]+)[,\s]+([\d.]+)[,\s]+([\d.]+)/)
  if (rgb) {
    return `rgba(${rgb[1]}, ${rgb[2]}, ${rgb[3]}, ${clamped})`
  }

  const hex = color.match(/^#([0-9a-f]{6})$/i)
  if (hex) {
    const value = parseInt(hex[1], 16)
    return `rgba(${(value >> 16) & 255}, ${(value >> 8) & 255}, ${value & 255}, ${clamped})`
  }

  return color
}

export function resolveChartTheme(): ChartTheme {
  const series = SERIES_TOKENS.map((token) => cssValue(token))
  const fillAlpha = cssNumber('--chart-fill-alpha', 0.7)
  const heatBase = cssNumber('--map-heat-alpha-base', 0.25)
  const heatRange = cssNumber('--map-heat-alpha-range', 0.35)
  const heat = cssValue('--color-map-heat')

  return {
    grid: cssValue('--color-chart-grid'),
    text: cssValue('--color-chart-text'),
    tooltipBg: cssValue('--color-chart-tooltip-bg'),
    tooltipBorder: cssValue('--color-chart-tooltip-border'),
    tooltipTitle: cssValue('--color-chart-tooltip-title'),
    tooltipBody: cssValue('--color-chart-tooltip-body'),
    doughnutBorder: cssValue('--color-chart-doughnut-border'),
    series,
    doughnut: series.map((color) => withAlpha(color, fillAlpha)),
    bars: {
      ipReputation: cssValue('--color-chart-ip-reputation'),
      botDetection: cssValue('--color-chart-bot-detection'),
      wafAnomaly: cssValue('--color-chart-waf-anomaly'),
      protocolAnomaly: cssValue('--color-chart-protocol-anomaly'),
    },
    scoreBand: {
      critical: cssValue('--color-chart-score-critical'),
      warning: cssValue('--color-chart-score-warning'),
      success: cssValue('--color-chart-score-success'),
    },
    map: {
      land: cssValue('--color-map-land'),
      stroke: cssValue('--color-map-stroke'),
      heat: (intensity: number) => withAlpha(heat, heatBase + intensity * heatRange),
    },
  }
}

export function useChartTheme(): ChartTheme {
  const { theme } = useTheme()
  const [chart, setChart] = useState<ChartTheme>(() => resolveChartTheme())

  useEffect(() => {
    setChart(resolveChartTheme())
  }, [theme])

  return chart
}
