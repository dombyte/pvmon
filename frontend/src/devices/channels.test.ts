import { describe, expect, it } from 'vitest'
import { channelLabel, channelTable } from './channels'

const ch = (meter: string, name: string) => ({ name, key: `${meter}/${name}`, unit: 'W' })
const block = (meter: string, names: string[]) => ({
  meter,
  label: meter,
  role: 'pv' as const,
  block: 'b',
  channels: names.map((n) => ch(meter, n)),
})

describe('channelTable', () => {
  const blocks = [block('a', ['voltage', 'power', 'pf']), block('b', ['power', 'soc'])]

  it('puts power first and lists channels without a value apart', () => {
    const t = channelTable(blocks, (k) => k !== 'a/pf')
    expect(t.columns).toEqual(['power', 'soc', 'voltage'])
    expect(t.rows[1]?.cells.voltage).toBeUndefined()
    expect(t.empty).toEqual([{ label: 'a', names: ['pf'] }])
  })

  it('keeps every channel until the first value arrives', () => {
    const t = channelTable(blocks, () => false)
    expect(t.columns).toEqual(['power', 'soc', 'voltage', 'pf'])
    expect(t.empty).toEqual([])
  })
})

describe('channelLabel', () => {
  const known = (n: string) => (n === 'power' ? 'Leistung' : null)

  it('translates names and phases, and keeps unknown names', () => {
    expect(channelLabel('power', known)).toBe('Leistung')
    expect(channelLabel('l2_power', known)).toBe('Leistung L2')
    expect(channelLabel('my_value', known)).toBe('my_value')
  })
})
