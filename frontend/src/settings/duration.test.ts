import { describe, expect, it } from 'vitest'
import { sameValue, split, toSeconds } from './duration'

describe('durations', () => {
  it('reads whole parts only', () => {
    expect(toSeconds('1h30m0s')).toBe(5400)
    expect(toSeconds('10y')).toBe(315_360_000)
    expect(['soon', '500ms', '', '1.5s'].map(toSeconds)).toEqual([null, null, null, null])
  })

  it('compares by meaning', () => {
    expect(sameValue('15m', '15m0s')).toBe(true)
    expect(sameValue('', '')).toBe(true)
    expect(sameValue('15m', '1h')).toBe(false)
  })

  it('splits into the largest exact unit', () => {
    expect(split('2h0m0s', ['m', 'h'])).toEqual({ n: '2', unit: 'h' })
    expect(split('90m', ['m', 'h'])).toEqual({ n: '90', unit: 'm' })
    expect(split('x', ['s', 'm'])).toEqual({ n: '', unit: 's' })
  })
})
