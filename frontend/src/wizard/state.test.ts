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
})
