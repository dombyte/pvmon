import { describe, expect, it } from 'vitest'
import { channelTable } from './channels'
import { meterGroups } from './meters'

const block = (meter: string, role: string, names: string[]) => ({
  meter,
  label: meter,
  role,
  block: meter,
  channels: names.map((name) => ({ name, key: `${meter}/${name}` })),
})

describe('meter groups', () => {
  it('groups by kind and splits power, charge, energy and the rest', () => {
    const table = channelTable(
      [
        block('meter', 'backup', ['power']),
        block('roof', 'pv', ['voltage', 'energy_out', 'power']),
        block('bat', 'battery', ['soc', 'power', 'energy_out', 'energy_in']),
        block('south', 'pv', ['current', 'power']),
        block('car', 'consumer', ['power', 'state']),
      ],
      () => false,
    )
    const groups = meterGroups(table, (b) => b.role)
    expect(groups.map((g) => [g.kind, g.meters.map((m) => m.block.meter)])).toEqual([
      ['pv', ['roof', 'south']],
      ['battery', ['bat']],
      ['backup', ['meter']],
      ['consumer', ['car']],
    ])
    expect(groups[3]!.meters[0]!.state?.name).toBe('state')
    expect(groups[3]!.meters[0]!.details).toEqual([])
    const [roof, bat] = [groups[0]!.meters[0]!, groups[1]!.meters[0]!]
    expect(roof.power?.name).toBe('power')
    expect(roof.details.map((c) => c.name)).toEqual(['voltage'])
    expect(bat.soc?.name).toBe('soc')
    expect(bat.energy.map((c) => c.name)).toEqual(['energy_in', 'energy_out'])
    expect(bat.details).toEqual([])
  })
})
