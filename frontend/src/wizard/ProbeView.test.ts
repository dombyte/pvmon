import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { createAppI18n } from '@/i18n'
import ProbeView from './ProbeView.vue'

describe('ProbeView', () => {
  it('names the channels in the UI language', () => {
    const channel = { name: 'energy_in', unit: 'Wh', value: 1000 }
    const view = mount(ProbeView, {
      props: { result: { device: 'd', profile: 'p', verified: true, at: '2026-11-19T12:00:00Z', took_ms: 1, blocks: [{ name: 'total', role: 'grid', roles_allowed: ['grid'], channels: [channel] }] } },
      global: { plugins: [createAppI18n('de'), createPinia()] },
    })
    expect(view.text()).toContain('Energie Bezug')
    expect(view.text()).not.toContain('energy_in')
  })
})
