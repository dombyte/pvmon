import { describe, expect, it } from 'vitest'
import { deviceLine } from './line'

const at = '2026-11-12T03:00:00+01:00'

describe('deviceLine', () => {
  it('names the warning of an online device, else its state', () => {
    expect(deviceLine('online', { at, level: 'notice' })).toMatchObject({
      level: 'notice',
      since: at,
    })
    expect(deviceLine('online', { at, level: 'ok' })).toMatchObject({ level: null, since: at })
    expect(deviceLine('offline', { at, level: 'offline' })).toMatchObject({ level: null, since: at })
    expect(deviceLine('offline', { at, level: 'fault' }).since).toBeNull()
    expect(deviceLine('offline', { at, level: 'ok' }).since).toBeNull()
    expect(deviceLine('online', { at, level: 'offline' }).since).toBeNull()
    expect(deviceLine('online', null)).toMatchObject({ level: null, since: null })
  })

  it('ranks offline over fault over stale over warning over online', () => {
    const rank = [
      deviceLine('offline', null),
      deviceLine('online', { at, level: 'fault' }),
      deviceLine('stale', null),
      deviceLine('online', { at, level: 'notice' }),
      deviceLine('online', null),
    ].map((l) => l.rank)
    expect(rank).toEqual([...rank].sort((a, b) => b - a))
    expect(new Set(rank).size).toBe(rank.length)
  })
})
