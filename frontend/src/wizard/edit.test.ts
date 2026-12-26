import { describe, expect, it } from 'vitest'
import { detach, formOf, objectsOf, regrid, type BlockInfo, type DraftObject } from './draft'

const obj = (kind: DraftObject['kind'], id: string, body: object): DraftObject => ({
  kind,
  id,
  body: body as DraftObject['body'],
  locked: false,
})

describe('editing a stored draft', () => {
  it('keeps device keys without an input and an IPv6 address', () => {
    const dev = obj('device', 'wr', {
      profile: 'p',
      address: 'tcp://[fd00::5]:502',
      unit: 1,
      rollover: '23:59',
      netting: 'app',
    })
    const form = formOf(dev, [dev])
    expect([form.host, form.port]).toEqual(['[fd00::5]', '502'])
    expect(objectsOf(form, [dev])[0]?.body).toEqual(dev.body)
  })

  it('drops the keys of the old profile with the profile', () => {
    const dev = obj('device', 'wr', { profile: 'p', address: 'tcp://h:502', rollover: '23:59' })
    const form = { ...formOf(dev, [dev]), profile: 'q' }
    expect(objectsOf(form, [dev])[0]?.body).not.toHaveProperty('rollover')
  })

  it('moves children of a removed parent to the top', () => {
    const out = detach(
      [
        obj('meter', 'a', { role: 'consumer', parent: 'gone' }),
        obj('meter', 'b', { role: 'pv', parent: 'gone' }),
      ],
      ['gone'],
    )
    expect(out.map((m) => m.body)).toEqual([
      { role: 'consumer', parent: 'site' },
      { role: 'pv' },
    ])
  })

  it('gives the inverter the grid again when the dedicated meter goes', () => {
    const blocks: BlockInfo[] = [{ name: 'grid', role: 'grid', roles_allowed: [], channels: [] }]
    const inverter = obj('meter', 'wr-grid', { device: 'wr', source: 'grid', role: 'inverter' })
    expect(regrid([inverter], () => blocks)[0]?.body).toEqual({ device: 'wr', source: 'grid' })
  })
})
