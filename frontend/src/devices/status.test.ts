import { describe, expect, it } from 'vitest'
import type { StatusEvent, StatusLevel } from '@/api/types'
import { carried, dayBars, levelColor, levelFill, newest, statusDays } from './status'

const ev = (register: string, at: string, level: StatusLevel): StatusEvent => ({
  register,
  at: `${at}+01:00`,
  code: 0,
  level,
  texts: null,
})

describe('status history', () => {
  it('lists the days ending today', () => {
    expect(statusDays('2026-11-19', 3)).toEqual(['2026-11-17', '2026-11-18', '2026-11-19'])
  })

  it('finds the newest change and colours every level', () => {
    const cur = newest([ev('op', '2026-11-18T10:00:00', 'fault'), ev('op', '2026-11-18T11:00:00', 'ok')])
    expect(cur?.level).toBe('ok')
    expect(newest([])).toBeNull()
    expect(levelColor('offline')).toBe('var(--ink-2)')
    expect(levelColor(null)).toBe('var(--line)')
    expect(levelColor('none')).toBe('var(--line)')
  })
})

describe('day bars', () => {
  it('lines the server days up with the shown ones', () => {
    const answer = [{ date: '2026-11-05', level: 'fault' as const, spans: [{ level: 'fault' as const, ms: 5 }] }]
    expect(dayBars(answer, ['2026-11-04', '2026-11-05'], (s) => s.level)).toEqual({
      levels: [null, 'fault'],
      spans: [[], [{ key: 'fault', level: 'fault', ms: 5 }]],
    })
  })
})

describe('the repeated hour of the autumn change', () => {
  it('orders changes by time, not by text', () => {
    const later = { at: '2026-10-25T02:10:00+01:00', level: 'ok' as const }
    const earlier = { at: '2026-10-25T02:50:00+02:00', level: 'fault' as const }
    expect(newest([later, earlier])).toBe(later)
  })
})

describe('levelFill', () => {
  it('tells warning and fault from each other and from OK without colour', () => {
    expect(levelFill('ok')).toBe(levelColor('ok'))
    expect(levelFill('notice')).toMatch(/^repeating-linear-gradient\(45deg/)
    expect(levelFill('fault')).toMatch(/^repeating-linear-gradient\(0deg/)
  })
})

describe('states carried into a day', () => {
  const at = (day: string) => `2026-11-${day}T03:00:00+01:00`
  const events: StatusEvent[] = [
    { register: 'op', at: at('12'), code: 3, level: 'notice', texts: [] },
    { register: 'grid', at: at('10'), code: 1, level: 'fault', texts: [] },
    { register: 'grid', at: at('11'), code: 0, level: 'ok', texts: [] },
    { register: 'mode', at: at('15'), code: 2, level: 'fault', texts: [] },
  ]

  it('keeps what still held', () => {
    expect(carried(events, '2026-11-15').map((e) => e.register)).toEqual(['op'])
    expect(carried(events, '2026-11-12')).toEqual([])
  })
})
