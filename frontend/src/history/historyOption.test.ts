import { drawMs } from '@/charts/stackGrowth'
import { describe, expect, it } from 'vitest'
import type { Tokens } from '@/charts/tokens'
import { axisOption, historyOption, ratioOption, splitKeys, tooltipHTML, type HistoryText } from './historyOption'
import type { PeriodPoint } from './points'

const tokens = { 'ink-2': 'ink2', well: 'well', pv: 'pv', home: 'home', grid: 'grid', ev: 'ev' } as Tokens
const text: HistoryText = {
  lang: 'de',
  names: { pv: 'PV', consumption: 'Verbrauch <x>', gridIn: 'Bezug', gridOut: 'Einspeisung' } as HistoryText['names'],
  noData: 'keine Daten',
  incomplete: (days) => `fehlt: ${days.join(', ')}`,
  estimated: 'geschätzt',
  axis: (p) => p.start.slice(8),
  title: (p) => p.start,
}
const point = (start: string, pv: number | null): PeriodPoint => ({
  start,
  values: { pv, consumption: 2000, house: null, gridIn: null, gridOut: null } as PeriodPoint['values'],
  selfSufficiency: null, selfConsumption: null,
  missing: [],
  estimated: false,
})

interface Bar {
  data: ({ value: number; itemStyle: { opacity: number; borderRadius: number[] | 0 } } | null)[]
  itemStyle: { color: string }
}

describe('history option', () => {
  const pts = [point('2026-11-18', 4000), point('2026-11-19', null)]

  it('leaves gaps for missing periods and dims unselected bars', () => {
    const o = historyOption(pts, ['pv', 'consumption'], 0, tokens, text, false) as {
      series: Bar[]
      xAxis: { data: string[] }
    }
    expect(o.xAxis.data).toEqual(['18', '19'])
    const [pv, cons] = o.series
    expect(pv?.itemStyle.color).toBe('pv')
    expect(pv?.data[0]).toEqual({ value: 4, itemStyle: { opacity: 1, borderRadius: [4, 4, 0, 0] } })
    expect(pv?.data[1]).toBeNull()
    expect(cons?.data[1]?.itemStyle.opacity).toBeLessThan(1)
  })

  it('stacks house and loadpoints in place of the consumption', () => {
    const split = point('2026-11-18', null)
    split.values = { ...split.values, house: -500, wallbox: 2500 }
    const old = point('2026-11-19', null)
    old.values = { ...old.values, wallbox: 100 }
    const data = (keys: Parameters<typeof historyOption>[1]) =>
      (historyOption([split, old], keys, null, tokens, text, false) as { series: Bar[] }).series.map(
        (s) => s.data.map((d) => d?.value ?? null),
      )
    expect(data(['consumption', 'house', 'wallbox'])).toEqual([
      [null, 2],
      [-0.5, null],
      [2.5, null],
    ])
    expect(data(['consumption'])).toEqual([[2, 2]])
    // Only the segment on top is round; the negative house value below it is not.
    const o = historyOption([split, old], ['consumption', 'house', 'wallbox'], null, tokens, text, false)
    const radius = (o as { series: Bar[] }).series.map((s) => s.data.map((d) => d?.itemStyle.borderRadius))
    expect(radius).toEqual([
      [undefined, [4, 4, 0, 0]],
      [0, undefined],
      [[4, 4, 0, 0], undefined],
    ])
  })

  it('starts a stacked segment when the one below it is drawn', () => {
    const p = point('2026-11-18', null)
    p.values = { ...p.values, house: 1000, wallbox: 3000 }
    const o = historyOption([p], ['house', 'wallbox'], null, tokens, text, true)
    type Timed = Record<'animationDelay' | 'animationDuration', (i: number) => number>
    const [house, wallbox] = (o as { series: [Timed, Timed] }).series
    expect(wallbox.animationDelay(0)).toBe(house.animationDuration(0))
    expect(wallbox.animationDelay(0) + wallbox.animationDuration(0)).toBe(drawMs)
  })

  it('gives the grid its own chart, feed-in hanging below the import', () => {
    expect(splitKeys(['pv', 'consumption', 'gridIn', 'gridOut'])).toEqual({
      main: ['pv', 'consumption'],
      grid: ['gridIn', 'gridOut'],
    })
    const p = point('2026-11-18', null)
    p.values = { ...p.values, gridIn: 1000, gridOut: 3000 }
    const o = historyOption([p], ['gridIn', 'gridOut'], null, tokens, text, false)
    const series = (o as { series: (Bar & { barGap?: string })[] }).series
    expect(series.map((s) => s.data[0]?.value)).toEqual([1, -3])
    expect(series[1]?.barGap).toBe('-100%')
    expect(series[1]?.data[0]?.itemStyle.borderRadius).toEqual([0, 0, 4, 4])
  })

  it('never steps the value axis below its one printed decimal', () => {
    const o = historyOption(pts, ['pv'], null, tokens, text, false)
    expect((o as { yAxis: { minInterval: number } }).yAxis.minInterval).toBe(0.1)
  })

  it('scales the fixed value axis by the highest and lowest column alone', () => {
    const a = point('2026-11-18', 4000)
    a.values = { ...a.values, house: -500, wallbox: 2500, heater: 3000 }
    const chart = historyOption([a, ...pts], ['pv', 'house', 'wallbox', 'heater'], 0, tokens, text, true)
    type Drawn = { yAxis: { min: unknown }; tooltip?: object; series: { data: number[] }[] }
    const axis = axisOption(chart) as unknown as Drawn
    expect(axis.yAxis.min).toBe((chart as unknown as Drawn).yAxis.min)
    expect(axis.tooltip).toBeUndefined()
    // The stack sums its positive parts; the negative house value stays by itself.
    expect(axis.series.map((s) => s.data)).toEqual([[-0.5], [5.5]])
    const empty = historyOption([point('2026-11-18', null)], ['pv'], null, tokens, text, false)
    expect((axisOption(empty) as unknown as Drawn).series).toEqual([])
  })

  it('escapes the tooltip and shows missing values', () => {
    const html = tooltipHTML(pts[1]!, ['pv', 'consumption'], tokens, text)
    expect(html).toContain('background:pv')
    expect(html).toContain('keine Daten')
    expect(html).toContain('Verbrauch &#60;x&#62;')
  })

  it('marks incomplete periods on the axis and names the days in the tooltip', () => {
    const p = { ...point('2026-11-18', 4000), missing: ['2026-11-18'], estimated: true }
    const o = historyOption([p], ['pv'], null, tokens, text, false) as { xAxis: { data: string[] } }
    expect(o.xAxis.data).toEqual(['18*'])
    const html = tooltipHTML(p, ['pv'], tokens, text)
    expect(html).toContain('* fehlt: 2026-11-18')
    expect(html).toContain('≈ geschätzt')
  })
})

describe('ratio option', () => {
  const at = (start: string, v: number | null) => ({ ...point(start, 1), selfSufficiency: v })
  const pts = [at('2026-11-17', 40), at('2026-11-18', null), at('2026-11-19', 60)]
  const names = { selfSufficiency: 'Autarkie', selfConsumption: 'Eigenverbrauch' }

  it('draws one line per ratio with gaps, and shows lone points', () => {
    const o = ratioOption(pts, ['selfSufficiency', 'selfConsumption'], names, tokens, text, false) as {
      series: { data: (number | null)[]; showSymbol: boolean; lineStyle: { type: string } }[]
    }
    expect(o.series.map((s) => s.lineStyle.type)).toEqual(['solid', 'dashed'])
    expect(o.series[0]?.data).toEqual([40, null, 60])
    expect(o.series[0]?.showSymbol).toBe(true)
    expect(o.series[1]?.showSymbol).toBe(false)
  })

  it('has the time axis of the bar charts', () => {
    const o = ratioOption(pts, ['selfSufficiency'], names, tokens, text, false)
    expect((o as { xAxis: object }).xAxis).toEqual({ type: 'category', data: ['17', '18', '19'] })
  })
})
