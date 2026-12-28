// The energy view of a day (spec 11.3): running totals, where the consumption came from,
// where the PV went and the figures of the day. Pure.
import type { EnergySeries, GaugeSeries, SiteModel } from '@/api/types'
import { numberOf } from '@/energy/rows'
import { running } from './model'

const slotsPerHour = 4
/** Night base load: the lowest slot before this server time. */
const nightEnd = '06:00'

/** Energies of one day or slot in Wh. */
export interface Totals {
  pv: number
  consumption: number
  gridIn: number
  gridOut: number
  charge: number
  discharge: number
}

export interface Parts {
  solar: number
  battery: number
  grid: number
}

/** One 15-minute slot in Wh, null without data. */
export type EnergySlot = {
  time: string
  /** A series of the site is missing or incomplete here, as the report counts it (spec 12). */
  gap: boolean
  /** Still filling: its energy counts, but is too low to read as a power. */
  running: boolean
} & Record<keyof Totals | 'house', number | null>

const seriesOf: Record<keyof Totals | 'house', string> = {
  pv: 'site/pv',
  consumption: 'site/consumption',
  house: 'site/house_rest',
  gridIn: 'site/grid_in',
  gridOut: 'site/grid_out',
  charge: 'site/battery_in',
  discharge: 'site/battery_out',
}
type Field = keyof typeof seriesOf
const fields = Object.keys(seriesOf) as Field[]

export function energySlots(
  series: Record<string, EnergySeries>,
  now = Date.now(),
): EnergySlot[] {
  const periods = series['site/consumption']?.values.map((v) => v.period) ?? []
  const maps = fields.map(
    (f) => [f, new Map(series[seriesOf[f]]?.values.map((v) => [v.period, v]))] as const,
  )
  const all = Object.values(series).map((s) => new Map(s.values.map((v) => [v.period, v])))
  return periods.map((at) => ({
    time: at.slice(11, 16),
    running: running(at, now),
    gap: all.some((m) => {
      const v = m.get(at)
      return !v?.complete || numberOf(v) === null
    }),
    ...(Object.fromEntries(maps.map(([f, m]) => [f, numberOf(m.get(at))])) as Record<Field, number | null>),
  }))
}

/**
 * Running total up to the first slot without data: a total that leaves energy out would
 * read as the real one.
 */
export function cumulative(slots: EnergySlot[], field: Field): (number | null)[] {
  let total: number | null = 0
  return slots.map((s) => {
    const v = s[field]
    total = total === null || v === null ? null : total + v
    return total
  })
}

/** The time of the first gap with data after it, null for none. */
export function firstGap(slots: EnergySlot[]): string | null {
  const i = slots.findIndex((s) => s.consumption === null)
  return i >= 0 && i < elapsedSlots(slots) ? slots[i]!.time : null
}

/** Where the consumption came from: the report's method (spec 12), each part capped. */
export function sources(t: Totals, gridCharge: number): Parts {
  const cons = Math.max(0, t.consumption)
  const grid = Math.min(Math.max(0, t.gridIn), cons)
  const battery = Math.min(Math.max(0, t.discharge - gridCharge), cons - grid)
  return { solar: Math.max(0, cons - grid - battery), battery, grid }
}

/** Where the PV went: used directly, into the battery, exported (grid). */
export function pvSplit(t: Totals, gridCharge: number): Parts {
  const kept = t.pv - t.gridOut
  const battery = Math.max(0, Math.min(t.charge - gridCharge, kept))
  return { solar: Math.max(0, kept - battery), battery, grid: Math.max(0, t.gridOut) }
}

const boughtCharge = (charge: number, gridIn: number) =>
  Math.min(Math.max(0, charge), Math.max(0, gridIn))

/**
 * Battery energy bought from the grid: min(charge, import) per slot; of the day totals
 * when a slot of the running or finished day has a gap.
 */
export function gridCharge(slots: EnergySlot[], day: Totals, count: number): number {
  const elapsed = slots.slice(0, count)
  if (elapsed.some((s) => s.gap)) return boughtCharge(day.charge, day.gridIn)
  return elapsed.reduce((sum, s) => sum + boughtCharge(s.charge ?? 0, s.gridIn ?? 0), 0)
}

/** Slots up to the last one with data: a running day has nothing after it yet. */
export function elapsedSlots(slots: EnergySlot[]): number {
  let n = slots.length
  while (n > 0 && slots[n - 1]!.consumption === null) n--
  return n
}

const startsHour = (time: string) => time.endsWith(':00')

/** Index of the hourly bar that holds slot `i`. */
export function hourOfSlot(times: string[], i: number): number {
  return times.slice(1, i + 1).filter(startsHour).length
}

/** Last slot of hourly bar `hour`: its running total is the total at the end of the bar. */
export function lastSlotOfHour(times: string[], hour: number): number {
  const next = times.findIndex((_, i) => hourOfSlot(times, i) > hour)
  return (next < 0 ? times.length : next) - 1
}

/** The sources per hour in Wh, null for an hour without any slot. */
export function hourlySources(slots: EnergySlot[]): { time: string; parts: Parts | null }[] {
  // By position, not by name: the repeated hour of the autumn change stays two hours.
  const hours: { time: string; parts: Parts | null }[] = []
  for (const s of slots) {
    if (startsHour(s.time) || !hours.length) {
      hours.push({ time: `${s.time.slice(0, 2)}:00`, parts: null })
    }
    const hour = hours.at(-1)!
    const sum = hour.parts
    if (s.consumption === null) continue
    const t = {
      pv: s.pv ?? 0,
      consumption: s.consumption,
      gridIn: s.gridIn ?? 0,
      gridOut: s.gridOut ?? 0,
      charge: s.charge ?? 0,
      discharge: s.discharge ?? 0,
    }
    const p = sources(t, boughtCharge(t.charge, t.gridIn))
    hour.parts = {
      solar: (sum?.solar ?? 0) + p.solar,
      battery: (sum?.battery ?? 0) + p.battery,
      grid: (sum?.grid ?? 0) + p.grid,
    }
  }
  return hours
}

/** A power in W and the slot it was in. */
export interface Peak {
  watts: number
  time: string
}

export interface DayFacts {
  pvPeak: Peak | null
  usePeak: Peak | null
  socRange: { min: number; max: number } | null
  /** Discharged energy ÷ capacity of all batteries. */
  cycles: number | null
  /** Lowest power of the house (or consumption) before 06:00, W. */
  baseLoad: number | null
}

function peak(slots: EnergySlot[], field: 'pv' | 'consumption'): Peak | null {
  let best: Peak | null = null
  for (const s of slots) {
    const v = s[field]
    if (v !== null && v > 0 && v * slotsPerHour > (best?.watts ?? 0)) {
      best = { watts: v * slotsPerHour, time: s.time }
    }
  }
  return best
}

/** Capacity of all batteries in Wh, null when one of them has none. */
function capacity(site: SiteModel): number | null {
  const batteries = site.meters.filter((m) => m.role === 'battery' && (!m.parent || m.parent === 'site'))
  if (!batteries.length || batteries.some((m) => !m.capacity_wh)) return null
  return batteries.reduce((sum, m) => sum + m.capacity_wh!, 0)
}

export function dayFacts(
  site: SiteModel,
  slots: EnergySlot[],
  soc: GaugeSeries | undefined,
  discharged: number | null,
): DayFacts {
  const points = soc?.points ?? []
  const cap = capacity(site)
  const night = slots
    .filter((s) => s.time < nightEnd && !s.running)
    .map((s) => s.house ?? s.consumption)
    .filter((v): v is number => v !== null && v >= 0)
  return {
    pvPeak: peak(slots, 'pv'),
    usePeak: peak(slots, 'consumption'),
    socRange: points.length
      ? { min: Math.min(...points.map((p) => p.min)), max: Math.max(...points.map((p) => p.max)) }
      : null,
    cycles: cap && discharged !== null ? discharged / cap : null,
    baseLoad: night.length ? Math.min(...night) * slotsPerHour : null,
  }
}
