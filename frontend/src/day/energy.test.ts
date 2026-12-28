import { describe, expect, it } from 'vitest'
import type { EnergySeries, GaugeSeries, SiteModel } from '@/api/types'
import {
  cumulative,
  firstGap,
  dayFacts,
  elapsedSlots,
  energySlots,
  gridCharge,
  hourlySources,
  hourOfSlot,
  lastSlotOfHour,
  pvSplit,
  sources,
} from './energy'

const series = (name: string, wh: (number | null)[], times: string[]): EnergySeries => ({
  name,
  unit: 'Wh',
  values: wh.map((v, i) => ({
    period: `2026-11-18T${times[i]}:00+01:00`,
    wh: v,
    complete: v !== null,
    estimated: false,
    missing_days: 0,
    missing: [],
  })),
})

const times = ['05:30', '05:45', '12:00', '12:15']
const slots = energySlots({
  'site/consumption': series('site/consumption', [100, null, 500, 400], times),
  'site/pv': series('site/pv', [0, null, 900, 300], times),
  'site/grid_in': series('site/grid_in', [100, null, 0, 100], times),
  'site/battery_in': series('site/battery_in', [50, null, 200, 0], times),
})

const day = { pv: 10000, consumption: 8000, gridIn: 2000, gridOut: 3000, charge: 3000, discharge: 2500 }

const site = (capacity?: number) =>
  ({ meters: [{ id: 'bat', role: 'battery', capacity_wh: capacity }] }) as unknown as SiteModel

describe('hour links', () => {
  const times = ['00:00', '00:15', '00:30', '00:45', '01:00', '01:15']
  it('maps slots to bars and bars to their last slot', () => {
    expect(times.map((_, i) => hourOfSlot(times, i))).toEqual([0, 0, 0, 0, 1, 1])
    expect([lastSlotOfHour(times, 0), lastSlotOfHour(times, 1)]).toEqual([3, 5])
  })
})

describe('day energies', () => {
  it('ends the running total at the first gap', () => {
    expect(cumulative(slots, 'consumption')).toEqual([100, null, null, null])
    expect(firstGap(slots)).toBe('05:45')
    expect(firstGap(energySlots({ 'site/consumption': series('c', [1, null], times) }))).toBeNull()
  })

  it('counts an incomplete value as a gap', () => {
    const part = series('site/grid_in', [1], times)
    part.values[0]!.complete = false
    const got = energySlots({ 'site/consumption': series('c', [1], times), 'site/grid_in': part })
    expect(got[0]?.gap).toBe(true)
  })

  it('splits like the report, adding up to consumption and PV', () => {
    // 500 Wh bought into the battery count once, as grid.
    expect(sources(day, 500)).toEqual({ solar: 4000, battery: 2000, grid: 2000 })
    expect(pvSplit(day, 500)).toEqual({ solar: 4500, battery: 2500, grid: 3000 })
    expect(sources({ ...day, gridIn: 9999 }, 0)).toEqual({ solar: 0, battery: 0, grid: 8000 })
  })

  it('takes the grid charge per slot, or from the day totals with a gap', () => {
    const full = slots.filter((s) => s.consumption !== null)
    expect(gridCharge(full, day, full.length)).toBe(50)
    expect(gridCharge(slots, day, slots.length)).toBe(2000)
    expect(elapsedSlots(energySlots({ 'site/consumption': series('c', [1, null], times) }))).toBe(1)
  })

  it('sums the sources per hour and leaves empty hours empty', () => {
    expect(hourlySources(slots)).toEqual([
      { time: '05:00', parts: { solar: 0, battery: 0, grid: 100 } },
      { time: '12:00', parts: { solar: 800, battery: 0, grid: 100 } },
    ])
    const none = energySlots({ 'site/consumption': series('c', [null], times) })
    expect(hourlySources(none)).toEqual([{ time: '05:00', parts: null }])
  })

  it('finds peaks, SoC range, cycles and the base load', () => {
    const soc = { points: [{ min: 20, max: 40 }, { min: 35, max: 90 }] } as GaugeSeries
    expect(dayFacts(site(5000), slots, soc, 2500)).toEqual({
      pvPeak: { watts: 3600, time: '12:00' },
      usePeak: { watts: 2000, time: '12:00' },
      socRange: { min: 20, max: 90 },
      cycles: 0.5,
      baseLoad: 400,
    })
    expect(dayFacts(site(), [], undefined, 2500)).toEqual({
      pvPeak: null,
      usePeak: null,
      socRange: null,
      cycles: null,
      baseLoad: null,
    })
  })
})
