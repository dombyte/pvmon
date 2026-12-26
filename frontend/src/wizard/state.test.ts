import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { ConfigObject } from '@/api/types'
import { createWizard, type Wizard } from './state'

function wizard(): Wizard {
  let w!: Wizard
  mount({
    setup: () => {
      w = createWizard()
      return () => null
    },
  })
  return w
}

describe('wizard state', () => {
  it('puts a stored meter back with its ID and settings when its block is ticked again', () => {
    const w = wizard()
    const stored = {
      kind: 'meter',
      id: 'wb-garage',
      body: { device: 'wb', source: 'main', label: 'Garage' },
      locked: false,
    } as unknown as ConfigObject
    w.reset([stored])
    w.dropMeter('wb-garage')
    w.propose('wb', [{ name: 'main', role: 'consumer', roles_allowed: [], channels: [] }])
    expect(w.draft.value).toEqual([stored])
  })

  const meter = (id: string, body: object) =>
    ({ kind: 'meter', id, body, locked: false }) as unknown as ConfigObject
  const block = (name: string, role: string) => ({ name, role, roles_allowed: [], channels: [] })
  const pv = meter('pv', { device: 'wr', source: 'pv', role: 'pv' })
  const string = meter('pv-pv1', { device: 'wr', source: 'pv1', role: 'pv', parent: 'pv' })

  it('puts a string back below its PV total, whichever is ticked again', () => {
    const w = wizard()
    w.reset([pv, string])
    w.dropMeter('pv')
    w.propose('wr', [block('pv', 'pv')])
    expect(w.draft.value.find((o) => o.id === 'pv-pv1')?.body.parent).toBe('pv')
    w.dropMeter('pv')
    w.dropMeter('pv-pv1')
    w.propose('wr', [block('pv1', 'pv')])
    expect(w.draft.value[0]?.body.parent).toBeUndefined()
  })

  it('keeps exactly one grid meter through unticking and ticking it again', () => {
    const w = wizard()
    const own = meter('grid', { device: 'sh', source: 'main', role: 'grid' })
    const inverter = meter('wr-grid', { device: 'wr', source: 'grid', role: 'inverter' })
    w.profiles.value = [{ id: 'p', blocks: [block('grid', 'grid')] }] as never
    w.reset([own, inverter, pv])
    w.draft.value.push({ kind: 'device', id: 'wr', body: { profile: 'p' }, locked: false })
    w.dropMeter('pv')
    expect(w.draft.value.find((o) => o.id === 'wr-grid')?.body.role).toBe('inverter')
    w.dropMeter('grid')
    expect(w.draft.value.find((o) => o.id === 'wr-grid')?.body.role).toBeUndefined()
    w.propose('sh', [block('main', 'grid')])
    expect(w.draft.value.find((o) => o.id === 'wr-grid')?.body.role).toBe('inverter')
  })
})
