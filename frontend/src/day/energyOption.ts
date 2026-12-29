import { axisStep } from '@/charts/tokens'
// ECharts options of the day's energy view (spec 11.3, 11.7). Pure.
import type { EChartsCoreOption } from 'echarts/core'
import { stackGrowth } from '@/charts/stackGrowth'
import type { Tokens } from '@/charts/tokens'
import { tooltipBody, tooltipRow } from '@/charts/tooltip'
import { formatEnergy, formatNumber, type Lang } from '@/format'
import type { Parts } from './energy'

const whPerKwh = 1000
const gridPad = 8
const sideLeft = 44
const bottomPad = 24
const barMaxWidth = 18

export interface EnergyLine {
  name: string
  token: keyof Tokens
  /** Wh per slot, null without data. */
  data: (number | null)[]
}

interface Text {
  lang: Lang
  noData: string
}

const kwh = (v: number | null) => (v === null ? null : v / whPerKwh)

/** End of category `i`: the start of the next one. */
const end = (times: string[], i: number) => times[i + 1] ?? '24:00'

function base(
  times: string[],
  t: Tokens,
  x: Text,
  animate: boolean,
  title: (i: number) => string,
  rows: (i: number) => string[],
) {
  return {
    animation: animate,
    grid: { left: sideLeft, right: gridPad, top: gridPad, bottom: bottomPad, outerBoundsMode: 'none' },
    xAxis: { type: 'category', data: times, axisLabel: { hideOverlap: true } },
    yAxis: { type: 'value', minInterval: axisStep, axisLabel: { formatter: (v: number) => formatNumber(v, x.lang, 1, 0) } },
    tooltip: {
      trigger: 'axis',
      triggerOn: 'mousemove|click',
      confine: true,
      axisPointer: { type: 'line', lineStyle: { color: t['ink-2'], type: 'dashed' } },
      formatter: (p: { dataIndex: number }[]) => {
        const i = p[0]?.dataIndex ?? -1
        const body = times[i] === undefined ? [] : rows(i)
        return body.length ? tooltipBody(title(i), body) : ''
      },
    },
  }
}

const energy = (v: number | null, x: Text) => (v === null ? x.noData : formatEnergy(v, x.lang))

/** Running totals over the day, one line per quantity. */
export function cumulativeOption(
  times: string[],
  lines: EnergyLine[],
  t: Tokens,
  x: Text,
  animate: boolean,
): EChartsCoreOption {
  const rows = (i: number) =>
    lines.every((l) => (l.data[i] ?? null) === null)
      ? []
      : lines.map((l) => tooltipRow(l.name, energy(l.data[i] ?? null, x), t[l.token]))
  // A running total covers the day up to the end of its slot.
  const title = (i: number) => `${times[0]}–${end(times, i)}`
  return {
    ...base(times, t, x, animate, title, rows),
    series: lines.map((l) => ({
      type: 'line',
      name: l.name,
      data: l.data.map(kwh),
      showSymbol: false,
      connectNulls: false,
      lineStyle: { width: 2, color: t[l.token] },
      itemStyle: { color: t[l.token] },
    })),
  }
}

/** Stacked bars per hour: solar, battery, grid. */
export function sourcesOption(
  hours: { time: string; parts: Parts | null }[],
  names: Record<keyof Parts, string>,
  t: Tokens,
  x: Text,
  animate: boolean,
): EChartsCoreOption {
  const keys = ['solar', 'battery', 'grid'] as const
  const tokens = { solar: 'pv', battery: 'battery', grid: 'grid' } as const
  const at = (i: number, k: keyof Parts) => hours[i]?.parts?.[k] ?? null
  const rows = (i: number) =>
    hours[i]?.parts ? keys.map((k) => tooltipRow(names[k], energy(at(i, k), x), t[tokens[k]])) : []
  const data = keys.map((k) => hours.map((_, i) => kwh(at(i, k))))
  const times = hours.map((h) => h.time)
  // From the hour itself: in autumn 02:00 comes twice, so the next bar is not its end.
  const title = (i: number) =>
    `${times[i]}–${String(Number(times[i]!.slice(0, 2)) + 1).padStart(2, '0')}:00`
  return {
    ...base(times, t, x, animate, title, rows),
    // Changed bars grow again from zero (useChart); any other update is instant.
    animationDurationUpdate: 0,
    series: keys.map((k, n) => ({
      type: 'bar',
      name: names[k],
      stack: 'from',
      barMaxWidth,
      data: data[n],
      ...stackGrowth(data, n),
      itemStyle: { color: t[tokens[k]] },
    })),
  }
}
