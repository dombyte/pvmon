import { describe, expect, it } from 'vitest'
import { barsOn, levelOf, slotSpan, summarize } from './model'

const series = (meter: string, measured: number, estimated: number, missing: number) => ({
  meter,
  channel: 'energy_in',
  measured,
  estimated,
  missing,
})

describe('summarize', () => {
  it('splits the expected slots into measured, estimated and missing', () => {
    const q = summarize({
      slots: 10,
      series: [series('a', 10, 0, 0), series('b', 5, 2, 3), series('c', 3, 1, 6)],
    })
    expect(q).toMatchObject({ percent: 70, measured: 60, estimated: 10, missing: 30 })
    expect(q.level).toBe('patchy')
    expect(q.meters.map((m) => m.meter)).toEqual(['c', 'b', 'a'])
  })

  it('lists each meter once, with its worst counter', () => {
    const q = summarize({
      slots: 10,
      series: [series('a', 9, 1, 0), { ...series('a', 6, 0, 4), channel: 'energy_out' }],
    })
    expect(q.meters).toEqual([{ meter: 'a', missing: 4, estimated: 1 }])
  })

  it('shows 100 only for complete data', () => {
    expect(summarize({ slots: 1000, series: [series('a', 999, 0, 1)] }).percent).toBe(99)
  })

  it('has no value while nothing is expected', () => {
    const q = summarize({ slots: 0, series: [series('a', 0, 0, 0)] })
    expect(q).toMatchObject({ percent: null, level: null, missing: 0 })
  })

  it('grades the percentage', () => {
    expect([100, 95, 94, 80, 79, 60, 59].map(levelOf)).toEqual([
      'excellent',
      'excellent',
      'good',
      'good',
      'patchy',
      'patchy',
      'poor',
    ])
  })

  it('tells the time slots cover, in days once it is long', () => {
    expect(slotSpan(5)).toEqual({ ms: 4_500_000 })
    expect(slotSpan(240)).toEqual({ days: 2.5 })
  })

  it('turns whole bars on, as many as the quality earns', () => {
    const percents = [100, 95, 94, 80, 79, 60, 59, 40, 39, 1, 0, null]
    expect(percents.map(barsOn)).toEqual([5, 5, 4, 4, 3, 3, 2, 2, 1, 1, 0, 0])
  })
})
