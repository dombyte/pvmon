import { describe, expect, it } from 'vitest'
import type { Tokens } from '@/charts/tokens'
import { cumulativeOption, sourcesOption } from './energyOption'

const tokens = {} as Tokens
const text = { lang: 'de' as const, noData: '–' }

type Option = { tooltip: { formatter: (p: { dataIndex: number }[]) => string } }
const title = (option: object, i: number) =>
  /<p[^>]*>([^<]*)</.exec((option as Option).tooltip.formatter([{ dataIndex: i }]))?.[1]

describe('energy tooltip titles', () => {
  it('names the day up to the end of the slot for a running total', () => {
    const o = cumulativeOption(['00:00', '00:15', '23:45'], [], tokens, text, false)
    expect([title(o, 0), title(o, 2)]).toEqual(['00:00–00:15', '00:00–24:00'])
  })

  it('names the hour of a bar, also the repeated one in autumn', () => {
    const hours = ['01:00', '02:00', '02:00', '23:00'].map((time) => ({ time, parts: null }))
    const names = { solar: 's', battery: 'b', grid: 'g' }
    const o = sourcesOption(hours, names, tokens, text, false)
    expect([0, 1, 2, 3].map((i) => title(o, i))).toEqual([
      '01:00–02:00',
      '02:00–03:00',
      '02:00–03:00',
      '23:00–24:00',
    ])
  })
})
