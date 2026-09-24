import { useMemo } from 'react'

import { Line } from 'react-chartjs-2'
import {
  Chart as ChartJS, CategoryScale, LinearScale,
  PointElement, LineElement, Title, Tooltip, Legend, Filler,
  type ChartData, type ChartOptions,
} from 'chart.js'

import { useTheme } from '@/contexts/ThemeContext'
import { useChartTheme, type ChartTheme } from '@/lib/chartTheme'
import { growFromBaseline } from '@/lib/chartAnimation'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Title, Tooltip, Legend, Filler)

export interface TrafficPoint {
  label: string
  allow: number
  challenge: number
  block: number
}

export interface TrafficVisibility {
  allow: boolean
  challenge: boolean
  block: boolean
}

const SERIES: { key: keyof TrafficVisibility; label: string; light: string; dark: string }[] = [
  { key: 'allow', label: 'Clean', light: 'rgba(5, 150, 105, 0.6)', dark: 'rgba(16, 185, 129, 0.6)' },
  { key: 'challenge', label: 'Challenge', light: 'rgba(217, 119, 6, 0.6)', dark: 'rgba(245, 158, 11, 0.6)' },
  { key: 'block', label: 'Block', light: 'rgba(220, 38, 38, 0.6)', dark: 'rgba(239, 68, 68, 0.6)' },
]

function fillOf(color: string): string {
  return color.replace(/[\d.]+\)$/, '0.05)')
}

export function buildTrafficChartData(points: TrafficPoint[], visibility: TrafficVisibility, theme: string): ChartData<'line'> {
  return {
    labels: points.map((point) => point.label),
    datasets: SERIES.map((series) => {
      const color = theme === 'dark' ? series.dark : series.light
      return {
        label: series.label,
        data: points.map((point) => point[series.key]),
        borderColor: color,
        backgroundColor: fillOf(color),
        borderWidth: 2,
        fill: true,
        tension: 0.4,
        pointRadius: 3,
        pointHoverRadius: 5,
        pointBackgroundColor: color,
        hidden: !visibility[series.key],
      }
    }),
  }
}

export function buildTrafficChartOptions(chart: ChartTheme): ChartOptions<'line'> {
  return {
    ...growFromBaseline,
    responsive: true,
    maintainAspectRatio: false,
    interaction: { mode: 'index', intersect: false },
    scales: {
      x: {
        grid: { display: false },
        ticks: { font: { size: 11 }, color: chart.text },
        border: { display: false },
      },
      y: {
        beginAtZero: true,
        grid: { color: chart.grid },
        ticks: { font: { size: 11 }, color: chart.text },
        border: { display: false },
      },
    },
    plugins: {
      legend: { display: false },
      tooltip: {
        backgroundColor: chart.tooltipBg,
        titleColor: chart.tooltipTitle,
        bodyColor: chart.tooltipBody,
        borderColor: chart.tooltipBorder,
        borderWidth: 1,
        padding: 10,
        boxPadding: 5,
        usePointStyle: true,
      },
    },
  }
}

export function TrafficChart({ points, visibility }: { points: TrafficPoint[]; visibility: TrafficVisibility }) {
  const { theme } = useTheme()
  const chart = useChartTheme()
  const data = useMemo(() => buildTrafficChartData(points, visibility, theme), [points, visibility, theme])
  const options = useMemo(() => buildTrafficChartOptions(chart), [chart])

  return (
    <div style={{ height: 280 }}>
      <Line key={theme} data={data} options={options} />
    </div>
  )
}
