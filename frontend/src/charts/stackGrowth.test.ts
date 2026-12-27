import { describe, expect, it } from 'vitest'
import { drawMs, regrows, stackGrowth } from './stackGrowth'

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

describe('regrows', () => {
  const chart = (labels: string[], data: unknown[], update: number | undefined = 0) => ({
    animationDurationUpdate: update,
    xAxis: { data: labels },
    series: [{ name: 'PV', data }],
  })
  const before = chart(['1', '2', '3'], [1, 2, null])

  it.each([
    ['another range', chart(['4', '5', '6'], [1, 2, null]), true],
    ['other values in two columns', chart(['1', '2', '3'], [2, 3, null]), true],
    ['fewer columns', chart(['1'], [1]), true],
    ['live data in one column', chart(['1', '2', '3'], [1, 2, 3]), false],
    ['only the look of an item', chart(['1', '2', '3'], [{ value: 1 }, { value: 2 }, null]), false],
    ['a chart that animates its updates', chart(['4', '5', '6'], [4, 5, 6], 300), false],
  ])('%s', (_, after, want) => {
    expect(regrows(before, after)).toBe(want)
  })

  it('grows one column into an empty chart, and leaves the first draw to ECharts', () => {
    const none = chart(['1', '2', '3'], [null, null, null])
    expect(regrows(none, chart(['1', '2', '3'], [null, 5, null]))).toBe(true)
    expect(regrows(null, before)).toBe(false)
  })
})
