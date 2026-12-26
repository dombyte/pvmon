import { afterEach, describe, expect, it, vi } from 'vitest'
import { effectScope } from 'vue'
import { useToday } from './useToday'

afterEach(() => vi.useRealTimers())

describe('useToday', () => {
  it('moves to the next day at midnight', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-05-01T21:59:30Z'))
    const scope = effectScope()
    const today = scope.run(() => useToday('Europe/Berlin'))!
    expect(today.value).toBe('2026-05-01')
    vi.advanceTimersByTime(60_000)
    expect(today.value).toBe('2026-05-02')
    scope.stop()
  })
})
