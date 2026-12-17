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
  return {
    animation: animate,
    grid: { left: sideLeft, right: gridPad, top: gridPad, bottom: bottomPad, outerBoundsMode: 'none' },
    // An incomplete period carries the same "*" as the energy table.
    xAxis: { type: 'category', data: points.map((p) => x.axis(p) + (p.missing.length ? '*' : '')) },
    yAxis: {
      type: 'value',
      // A negative house value (meters disagree) stays visible below zero.
      min: (v: { min: number }) => Math.min(0, Math.floor(v.min)),
      axisLabel: { formatter: (v: number) => formatNumber(v, x.lang, 1, 0) },
    },
    tooltip: {
      trigger: 'axis',
      triggerOn: 'mousemove|click',
      confine: true,
      axisPointer: { type: 'shadow', shadowStyle: { color: t.well } },
      formatter: (params: { dataIndex: number }[]) => {
        const p = points[params[0]?.dataIndex ?? -1]
        return p ? tooltipHTML(p, keys, t, x) : ''
      },
    },
    series: keys.map((k) => ({
      type: 'bar',
      name: x.names[k],
      stack: isStacked(k) ? 'load' : undefined,
      barMaxWidth,
      itemStyle: { color: t[tokenOf[k]] },
      data: points.map((p, i) => {
        const v = barValue(p, k, keys)
        if (v === null) return null
        const opacity = selected === null || selected === i ? 1 : dimmed
        const round = !isStacked(k) || stackTop(p, keys) === k
        const borderRadius = round ? [barRadius, barRadius, 0, 0] : 0
        return { value: v / whPerKwh, itemStyle: { opacity, borderRadius } }
      }),
    })),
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
    grid: { left: sideLeft, right: gridPad, top: gridPad, bottom: gridPad, outerBoundsMode: 'none' },
    xAxis: { type: 'category', data: points.map((p) => x.axis(p)), axisLabel: { show: false } },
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
        if (!p) return ''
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
