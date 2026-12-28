import { describe, expect, it } from 'vitest'
import { filterLogs, otherFields, valuesOf } from './logs'

const lines = [
  { time: '1', level: 'info', component: 'http', message: 'listening' },
  { time: '2', level: 'warn', component: 'collector', device: 'wr1', error: 'i/o Timeout' },
  { time: '3', level: 'error', component: 'collector', device: 'warp', message: 'offline' },
]
const any = { level: 'all', component: '', device: '', text: '' } as const
const times = (f: Parameters<typeof filterLogs>[1]) => filterLogs(lines, f).map((e) => e.time)

describe('system log filter', () => {
  it('keeps the order and filters by level, field and text', () => {
    expect(times(any)).toEqual(['1', '2', '3'])
    expect(times({ ...any, level: 'warn' })).toEqual(['2', '3'])
    expect(times({ ...any, level: 'error' })).toEqual(['3'])
    expect(times({ ...any, component: 'collector', device: 'wr1' })).toEqual(['2'])
    expect(times({ ...any, text: ' timeout ' })).toEqual(['2'])
  })

  it('lists the values of a field and the fields a row does not show', () => {
    expect(valuesOf(lines, 'device')).toEqual(['warp', 'wr1'])
    expect(valuesOf(lines, 'device', 'goe')).toEqual(['goe', 'warp', 'wr1'])
    expect(otherFields(lines[1]!)).toEqual({ error: 'i/o Timeout' })
  })
})
