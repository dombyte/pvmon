import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import SegmentBar from '@/components/SegmentBar.vue'
import { createAppI18n } from '@/i18n'
import PowerNow from './PowerNow.vue'
import type { PowerState } from './power'

const state: PowerState = {
  nodes: [
    { kind: 'pv', power: 2000, meters: ['roof'] },
    { kind: 'house', power: 2000, meters: [] },
  ],
  soc: undefined,
  socApprox: false,
} as unknown as PowerState

describe('PowerNow', () => {
  it('keeps the total and the bar icons when the values are folded away', async () => {
    const w = mount(PowerNow, {
      props: { state },
      global: { plugins: [createPinia(), createAppI18n('de')] },
    })
    const total = () => w.findAll('p').find((p) => p.text().startsWith('gesamt'))
    await w.get('h2 button').trigger('click')
    expect(total()?.classes()).not.toContain('folded')
    expect(total()?.text()).toContain('2,0')
    for (const bar of w.findAllComponents(SegmentBar)) expect(bar.find('svg').exists()).toBe(true)
    await w.get('h2 button').trigger('click')
  })
})
