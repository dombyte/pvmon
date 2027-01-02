// Energy per period for the history chart, its detail card and the range sum (spec 11.8).
// Pure: driven by the energy answer only; values are matched by period key.
import type { EnergySeries, EnergyValue, SiteModel } from '@/api/types'
import type { Tokens } from '@/charts/tokens'
import { missingDays, numberOf } from '@/energy/rows'
import type { LocalDate } from '@/format/localdate'
import { periodKey, periods, type Range } from './range'

/** Shares in percent, drawn as lines under the bars. */
export type Ratio = 'selfSufficiency' | 'selfConsumption'

/** Bar series of the history; each only when the site has it. */
export type HistoryKey = 'pv' | 'consumption' | LoadKey | 'gridIn' | 'gridOut'
/** The parts of the consumption on a site with loadpoints. */
type LoadKey = 'house' | 'wallbox' | 'heatpump' | 'heater' | 'other'

const seriesOf: Record<HistoryKey | Ratio, string> = {
  pv: 'site/pv',
  consumption: 'site/consumption',
  house: 'site/house_rest',
  wallbox: 'site/loadpoints/wallbox',
  heatpump: 'site/loadpoints/heatpump',
  heater: 'site/loadpoints/heater',
  other: 'site/loadpoints/other',
  gridIn: 'site/grid_in',
  gridOut: 'site/grid_out',
  selfSufficiency: 'site/self_sufficiency',
  selfConsumption: 'site/self_consumption',
}

/** The site series behind a key. */
export const historySeriesName = (k: HistoryKey): string => seriesOf[k]

/** Colour token per key. */
export const tokenOf: Record<HistoryKey, keyof Tokens> = {
  pv: 'pv',
  consumption: 'home',
  house: 'home',
  wallbox: 'ev',
  heatpump: 'heatpump',
  heater: 'heater',
  other: 'other',
  gridIn: 'grid',
  gridOut: 'ink-2',
}

const loadpointKeys: LoadKey[] = ['wallbox', 'heatpump', 'heater', 'other']
const order: HistoryKey[] = ['pv', 'consumption', 'house', ...loadpointKeys, 'gridIn', 'gridOut']

/** Whether a key is a part of the consumption (stacked in the chart). */
export function isLoadPart(k: HistoryKey): boolean {
  return k === 'house' || (loadpointKeys as HistoryKey[]).includes(k)
}

/** The bar keys of a site, in fixed order. */
export function historyKeys(site: SiteModel): HistoryKey[] {
  const has = [...site.site_series, ...site.past_series]
  return withHouse(order.filter((k) => has.includes(seriesOf[k])))
}

/** Without loadpoints the house equals the consumption. */
function withHouse(keys: HistoryKey[]): HistoryKey[] {
  return keys.some((k) => k !== 'house' && isLoadPart(k)) ? keys : keys.filter((k) => k !== 'house')
}

/** The keys that only removed meters have. */
export function removedKeys(site: SiteModel): HistoryKey[] {
  return order.filter((k) => site.past_series.includes(seriesOf[k]))
}

/** The keys to show: one of a removed meter only when the range has its energy. */
export function keysWithData(
  keys: HistoryKey[],
  removed: HistoryKey[],
  points: PeriodPoint[],
): HistoryKey[] {
  return withHouse(keys.filter((k) => !removed.includes(k) || points.some((p) => p.values[k])))
}

/**
 * Keys with a toggle chip. With loadpoints the consumption is the sum of its parts: it
 * stays in the details and sums but has no bar of its own to toggle.
 */
export function chipKeys(keys: HistoryKey[]): HistoryKey[] {
  return keys.includes('house') ? keys.filter((k) => k !== 'consumption') : keys
}

/**
 * The ratios of a site: self-sufficiency (every site has it), self-consumption only with
 * PV. The live list site_series does not carry ratios.
 */
export function historyRatios(site: SiteModel): Ratio[] {
  const pv = site.site_series.includes(seriesOf.pv)
  return pv ? ['selfSufficiency', 'selfConsumption'] : ['selfSufficiency']
}

/** Series to request: the bars plus the ratios. */
export function historySeries(site: SiteModel): string[] {
  return [...historyKeys(site), ...historyRatios(site)].map((k) => seriesOf[k])
}

export interface PeriodPoint {
  /** First day of the period. */
  start: LocalDate
  /** Wh per key, null without data. */
  values: Record<HistoryKey, number | null>
  selfSufficiency: number | null
  selfConsumption: number | null
  /** Days of the period with missing data, sorted. */
  missing: string[]
  estimated: boolean
}

/** One point per period of the range, oldest first. */
export function periodPoints(series: Record<string, EnergySeries>, r: Range): PeriodPoint[] {
  const maps = Object.fromEntries(
    Object.entries(seriesOf).map(([k, name]) => [
      k,
      new Map((series[name]?.values ?? []).map((v) => [v.period, v])),
    ]),
  ) as Record<keyof typeof seriesOf, Map<string, EnergyValue>>
  return periods(r).map((start) => {
    const key = periodKey(r.gran, start)
    const at = (k: keyof typeof seriesOf) => maps[k].get(key)
    const values = Object.fromEntries(order.map((k) => [k, numberOf(at(k))])) as PeriodPoint['values']
    const all = order.map(at).filter((v): v is EnergyValue => v !== undefined)
    return {
      start,
      values,
      selfSufficiency: numberOf(at('selfSufficiency')),
      selfConsumption: numberOf(at('selfConsumption')),
      missing: missingDays(all),
      estimated: all.some((v) => v.estimated),
    }
  })
}

export interface RangeSum {
  values: Record<HistoryKey, number | null>
  /** Self-sufficiency of the summed energies, null without consumption. */
  selfSufficiency: number | null
  /** Self-consumption of the summed energies, null without PV. */
  selfConsumption: number | null
  /** Periods without any data, of all periods. */
  empty: number
  total: number
}

const fullPercent = 100

/**
 * (total − lost) / total in percent, clamped, over the periods that have both; null
 * without a total.
 */
function keptShare(points: PeriodPoint[], of: HistoryKey, loss: HistoryKey): number | null {
  let total = 0
  let lost = 0
  for (const p of points) {
    const t = p.values[of]
    const l = p.values[loss]
    if (t === null || l === null) continue
    total += t
    lost += l
  }
  if (total <= 0) return null
  return Math.min(fullPercent, Math.max(0, (fullPercent * (total - lost)) / total))
}

/** Sums of the range over the periods with data. */
export function rangeSum(points: PeriodPoint[], keys: HistoryKey[], today?: LocalDate): RangeSum {
  const values = Object.fromEntries(order.map((k) => [k, null])) as RangeSum['values']
  for (const p of points) {
    for (const k of keys) {
      const v = p.values[k]
      if (v !== null) values[k] = (values[k] ?? 0) + v
    }
  }
  // A period with grid energy but no consumption (hidden or unknown): a sum without it would
  // read as the consumption of the whole range. The running day does not count: its PV
  // meters can have no data yet.
  for (const k of ['consumption', 'house'] as const) {
    const lacks = (p: PeriodPoint) =>
      p.start !== today && p.values.gridIn !== null && p.values[k] === null
    if (points.some(lacks)) values[k] = null
  }
  // A site without the other side has no such ratio.
  const ratio = (of: HistoryKey, loss: HistoryKey) =>
    keys.includes(of) && keys.includes(loss) ? keptShare(points, of, loss) : null
  const empty = points.filter((p) => keys.every((k) => p.values[k] === null)).length
  return {
    values,
    selfSufficiency: ratio('consumption', 'gridIn'),
    selfConsumption: ratio('pv', 'gridOut'),
    empty,
    total: points.length,
  }
}

