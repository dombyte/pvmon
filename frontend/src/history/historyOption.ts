import { stackGrowth } from '@/charts/stackGrowth'
import { axisStep } from '@/charts/tokens'
// ECharts option of the history bars (spec 11.7, 11.8). Pure: everything the chart shows
// comes in as arguments, so it is tested without a DOM or ECharts.
import type { EChartsCoreOption } from 'echarts/core'
import type { Tokens } from '@/charts/tokens'
import { escapeHTML, tooltipBody, tooltipRow } from '@/charts/tooltip'
import { formatEnergy, formatNumber, formatPercent, type Lang } from '@/format'
import { isLoadPart, tokenOf, type HistoryKey, type PeriodPoint, type Ratio } from './points'

export interface HistoryText {
  lang: Lang
  names: Record<HistoryKey, string>
  noData: string
  /** Note of a period with missing days; gets the formatted day list. */
  incomplete: (days: string[]) => string
  estimated: string
  /** Axis label of a period. */
  axis: (p: PeriodPoint) => string
  /** Tooltip heading of a period. */
  title: (p: PeriodPoint) => string
}

const whPerKwh = 1000
const barMaxWidth = 14
const barRadius = 4
const gridPad = 8
// Fixed margins, so the periods of the bar and the ratio chart line up.
const sideLeft = 44
const bottomPad = 24
const fullPercent = 100
const dimmed = 0.45
const outShade = 0.55

const margins = { left: sideLeft, right: gridPad }

/** An incomplete period carries the same "*" as the energy table. */
const axisText = (p: PeriodPoint, x: HistoryText) => x.axis(p) + (p.missing.length ? '*' : '')

/** Tooltip body of one period: every visible series. */
export function tooltipHTML(p: PeriodPoint, keys: HistoryKey[], t: Tokens, x: HistoryText): string {
  const rows = keys.map((k) => {
    const v = p.values[k]
    return tooltipRow(x.names[k], v === null ? x.noData : formatEnergy(v, x.lang), t[tokenOf[k]])
  })
  const notes = [p.missing.length && `* ${x.incomplete(p.missing)}`, p.estimated && `≈ ${x.estimated}`]
  const foot = notes.filter(Boolean).map((n) => `<div style="opacity:.7">${escapeHTML(String(n))}</div>`)
  return tooltipBody(x.title(p), rows, foot.join(''))
}

/**
 * The bar value of a key. House and loadpoints are stacked and replace the consumption
 * bar; a period without house value shows the consumption alone.
 */
function barValue(p: PeriodPoint, k: HistoryKey, keys: HistoryKey[]): number | null {
  const split = p.values.house !== null
  if (k === 'consumption' && split && keys.some(isLoadPart)) return null
  if (isLoadPart(k) && !split) return null
  return p.values[k]
}

const isStacked = (k: HistoryKey) => k === 'consumption' || isLoadPart(k)

/** The key whose segment ends the stack of a period, so only that one has a round top. */
function stackTop(p: PeriodPoint, keys: HistoryKey[]): HistoryKey | undefined {
  return keys.filter((k) => isStacked(k) && (barValue(p, k, keys) ?? 0) > 0).pop()
}

/**
 * Bars per visible key in kWh. A period without data has no bar (a gap, never a 0 bar);
 * bars outside the selected period are dimmed while one is selected.
 */
export function historyOption(
  points: PeriodPoint[],
  keys: HistoryKey[],
  selected: number | null,
  t: Tokens,
  x: HistoryText,
  animate: boolean,
): EChartsCoreOption {
  const stacked = keys.filter(isStacked)
  const stack = stacked.map((k) => points.map((p) => barValue(p, k, keys)))
  // A bar outside the stack is a stack of one: its neighbours grow at the same pace.
  const growth = (k: HistoryKey) =>
    isStacked(k)
      ? stackGrowth(stack, stacked.indexOf(k))
      : stackGrowth([points.map((p) => barValue(p, k, keys))], 0)
  return {
    animation: animate,
    // Changed bars grow again from zero (useChart); any other update is instant.
    animationDurationUpdate: 0,
    grid: { ...margins, top: gridPad, bottom: bottomPad, outerBoundsMode: 'none' },
    xAxis: { type: 'category', data: points.map((p) => axisText(p, x)) },
    yAxis: {
      type: 'value',
      minInterval: axisStep,
      // The grid chart is half as high: fewer lines.
      splitNumber: keys.includes('gridIn') || keys.includes('gridOut') ? 2 : undefined,
      // A negative house value (meters disagree) stays visible below zero.
      min: (v: { min: number }) => Math.min(0, Math.floor(v.min)),
      axisLabel: {
        // Feed-in hangs below zero but is not negative; a negative house value is.
        formatter: (v: number) =>
          formatNumber(keys.includes('gridOut') ? Math.abs(v) : v, x.lang, 1, 0),
      },
    },
    tooltip: {
      trigger: 'axis',
      triggerOn: 'mousemove|click',
      confine: true,
      axisPointer: { type: 'shadow', shadowStyle: { color: t.well } },
      formatter: (params: { dataIndex: number }[]) => {
        const p = points[params[0]?.dataIndex ?? -1]
        return p && keys.some((k) => p.values[k] !== null) ? tooltipHTML(p, keys, t, x) : ''
      },
    },
    series: keys.map((k) => ({
      type: 'bar',
      name: x.names[k],
      stack: isStacked(k) ? 'load' : undefined,
      ...growth(k),
      barMaxWidth,
      itemStyle: { color: t[tokenOf[k]] },
      // Feed-in hangs below the import of its period, paler: one column per period.
      barGap: k === 'gridOut' ? '-100%' : undefined,
      data: points.map((p, i) => {
        const v = barValue(p, k, keys)
        if (v === null) return null
        const out = k === 'gridOut'
        const shade = out ? outShade : 1
        const opacity = (selected === null || selected === i ? 1 : dimmed) * shade
        const round = !isStacked(k) || stackTop(p, keys) === k
        const ends = out ? [0, 0, barRadius, barRadius] : [barRadius, barRadius, 0, 0]
        const borderRadius = round ? ends : 0
        return { value: ((out ? -1 : 1) * v) / whPerKwh, itemStyle: { opacity, borderRadius } }
      }),
    })),
  }
}

interface Drawn {
  xAxis: object
  yAxis: object
  grid: object
  series: { stack?: string; data: (number | { value: number } | null)[] }[]
}

/** The lowest and highest column of a chart; like ECharts, a stack sums each sign by itself. */
function extent(series: Drawn['series']): number[] {
  const columns = new Map<string, number>()
  series.forEach((s, n) =>
    s.data.forEach((d, i) => {
      const v = typeof d === 'object' ? d?.value : d
      if (v === null || v === undefined) return
      const column = `${s.stack ?? n} ${v < 0} ${i}`
      columns.set(column, (columns.get(column) ?? 0) + v)
    }),
  )
  const sums = [...columns.values()]
  return sums.length ? [Math.min(...sums), Math.max(...sums)] : []
}

/**
 * The value axis of a chart alone, drawn over its left margin: it stays while the plot
 * scrolls under it. It scales by the two ends of the data, which are not drawn.
 */
export function axisOption(chart: EChartsCoreOption): EChartsCoreOption {
  const o = chart as unknown as Drawn
  return {
    ...chart,
    animation: false,
    tooltip: undefined,
    grid: { ...o.grid, right: 0 },
    xAxis: { ...o.xAxis, axisLabel: { show: false }, axisLine: { show: false } },
    yAxis: { ...o.yAxis, splitLine: { show: false } },
    // One point draws no line.
    series: extent(o.series).map((v) => ({ type: 'line', silent: true, showSymbol: false, data: [v] })),
  }
}

const gridKeys: HistoryKey[] = ['gridIn', 'gridOut']

/** The bars of the energy chart and of the grid chart below it. */
export function splitKeys(keys: HistoryKey[]): { main: HistoryKey[]; grid: HistoryKey[] } {
  return {
    main: keys.filter((k) => !gridKeys.includes(k)),
    grid: keys.filter((k) => gridKeys.includes(k)),
  }
}

/**
 * Self-sufficiency (solid) and self-consumption (dashed) per period in percent, in neutral
 * ink. A period without the ratio leaves a gap.
 */
export function ratioOption(
  points: PeriodPoint[],
  ratios: Ratio[],
  names: Record<Ratio, string>,
  t: Tokens,
  x: HistoryText,
  animate: boolean,
): EChartsCoreOption {
  const value = (v: number | null) => (v === null ? x.noData : formatPercent(v, x.lang))
  return {
    animation: animate,
    grid: { ...margins, top: gridPad, bottom: bottomPad, outerBoundsMode: 'none' },
    xAxis: { type: 'category', data: points.map((p) => axisText(p, x)) },
    yAxis: {
      type: 'value',
      min: 0,
      max: fullPercent,
      interval: fullPercent / 2,
      axisLabel: { formatter: (v: number) => formatNumber(v, x.lang, 0, 0) },
    },
    tooltip: {
      trigger: 'axis',
      triggerOn: 'mousemove|click',
      confine: true,
      formatter: (params: { dataIndex: number }[]) => {
        const p = points[params[0]?.dataIndex ?? -1]
        if (!p || ratios.every((r) => p[r] === null)) return ''
        return tooltipBody(x.title(p), ratios.map((r) => tooltipRow(names[r], value(p[r]), t['ink-2'])))
      },
    },
    series: ratios.map((r) => ({
      type: 'line',
      name: names[r],
      data: points.map((p) => p[r]),
      connectNulls: false,
      // A single period between gaps would be invisible without its symbol.
      showSymbol: points.length === 1 || points.some((_, i) => isolated(points, r, i)),
      lineStyle: { width: 2, color: t['ink-2'], type: r === 'selfSufficiency' ? 'solid' : 'dashed' },
      itemStyle: { color: t['ink-2'] },
    })),
  }
}

function isolated(points: PeriodPoint[], r: Ratio, i: number): boolean {
  const has = (n: number) => (points[n]?.[r] ?? null) !== null
  return has(i) && !has(i - 1) && !has(i + 1)
}
