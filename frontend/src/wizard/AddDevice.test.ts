import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h } from 'vue'
import { createAppI18n } from '@/i18n'
import AddDevice from './AddDevice.vue'
import { createWizard, type Wizard } from './state'

describe('AddDevice', () => {
  it('keeps earlier unsaved edits when it is cancelled', async () => {
    let wizard!: Wizard
    const meter = { kind: 'meter' as const, id: 'grid', body: {}, locked: false }
    const host = defineComponent(() => {
      wizard = createWizard()
      wizard.draft.value = [meter]
      return () => h(AddDevice)
    })
    const w = mount(host, {
      global: { plugins: [createAppI18n('de')], stubs: { ProfileStep: true } },
    })
    expect(w.findAll('li')).toHaveLength(4)
    wizard.setMeter({ ...meter, id: 'added' })
    await w.get('button').trigger('click')
    expect(wizard.draft.value.map((o) => o.id)).toEqual(['grid'])
    expect(w.findComponent(AddDevice).emitted('close')).toHaveLength(1)
  })
})
