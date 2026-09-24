import { useMemo } from 'react'

import { Doughnut } from 'react-chartjs-2'
import {
  Chart as ChartJS, ArcElement, Tooltip, Legend,
  type ChartData, type ChartOptions,
} from 'chart.js'

import { useChartTheme, type ChartTheme } from '@/lib/chartTheme'
import { chartEntryAnimation } from '@/lib/chartAnimation'

ChartJS.register(ArcElement, Tooltip, Legend)

export function buildDoughnutData(labels: string[], values: number[], chart: ChartTheme): ChartData<'doughnut'> {
  return {
    labels,
    datasets: [{
      data: values,
      backgroundColor: chart.doughnut,
      borderColor: chart.doughnutBorder,
      borderWidth: 2,
      hoverOffset: 4,
    }],
  }
}

export function buildDoughnutOptions(chart: ChartTheme, values: number[]): ChartOptions<'doughnut'> {
  return {
    ...chartEntryAnimation,
    responsive: true,
    maintainAspectRatio: false,
    cutout: '65%',
    plugins: {
      legend: {
        position: 'bottom',
        labels: {
          font: { size: 11 },
          color: chart.text,
          padding: 12,
          usePointStyle: true,
          pointStyle: 'circle',
        },
      },
      tooltip: {
        backgroundColor: chart.tooltipBg,
        titleColor: chart.tooltipTitle,
        bodyColor: chart.tooltipBody,
        borderColor: chart.tooltipBorder,
        borderWidth: 1,
        padding: 10,
        callbacks: {
          label: (context) => {
            const value = context.parsed
            const total = values.reduce((sum, count) => sum + count, 0)
            const percentage = total > 0 ? ((value / total) * 100).toFixed(1) : 0
            return `${context.label}: ${value} (${percentage}%)`
          },
        },
      },
    },
  }
}

export function InsightDoughnut({ labels, values }: { labels: string[]; values: number[] }) {
  const chart = useChartTheme()
  const data = useMemo(() => buildDoughnutData(labels, values, chart), [labels, values, chart])
  const options = useMemo(() => buildDoughnutOptions(chart, values), [chart, values])

  return (
    <div style={{ height: 240, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
      <Doughnut data={data} options={options} />
    </div>
  )
}
