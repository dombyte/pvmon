import { describe, expect, it } from 'vitest'
import { drawMs, stackGrowth } from './stackGrowth'

const timing = (stack: (number | null)[][], i: number) =>
  stack.map((_, n) => {
    const g = stackGrowth(stack, n)
    return [g.animationDelay(i), g.animationDuration(i)]
  })

describe('stackGrowth', () => {
  it('draws the segments one after the other', () => {
    expect(timing([[1], [2], [1]], 0)).toEqual([
      [0, drawMs / 4],
      [drawMs / 4, drawMs / 2],
      [(drawMs * 3) / 4, drawMs / 4],
    ])
  })

  it('grows a negative segment from zero on its own side', () => {
    expect(timing([[-1], [3], [1]], 0)).toEqual([
      [0, drawMs],
      [0, (drawMs * 3) / 4],
      [(drawMs * 3) / 4, drawMs / 4],
    ])
  })

  it('gives empty segments and empty bars no time', () => {
    expect(timing([[null], [2], [0]], 0)).toEqual([
      [0, 0],
      [0, drawMs],
      [0, 0],
    ])
    expect(timing([[null], [0]], 0)).toEqual([
      [0, 0],
      [0, 0],
    ])
  })
})
