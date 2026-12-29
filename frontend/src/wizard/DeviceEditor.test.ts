import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h } from 'vue'
import { createAppI18n } from '@/i18n'
import DeviceEditor from './DeviceEditor.vue'
import { createWizard, type Wizard } from './state'

describe('DeviceEditor', () => {
  it('does not take a new address without the password', async () => {
    let wizard!: Wizard
    const device = {
      kind: 'device' as const,
      id: 'w',
      body: { address: 'http://x', profile: 'p', auth: { user: 'u', password: '***' } },
      locked: false,
      updated_at: '',
    }
    const host = defineComponent(() => {
      wizard = createWizard()
      wizard.reset([device], 1)
      return () => h(DeviceEditor, { device: 'w' })
    })
    const w = mount(host, {
      attachTo: document.body,
      global: { plugins: [createAppI18n('en')] },
    })
    const password = w.get('input[type="password"]')
    expect((password.element as HTMLInputElement).value).toBe('')
    expect(w.text()).toContain('Leave empty to keep it')

    const url = w.findAll('input').find((i) => i.element.value === 'http://x')!
    await url.setValue('http://y')
    await w.get('form').trigger('submit')
    expect(password.attributes('aria-invalid')).toBe('true')
    expect(document.activeElement).toBe(password.element)
    expect(wizard.draft.value[0]!.body.address).toBe('http://x')

    await password.setValue('secret')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(wizard.draft.value[0]!.body).toMatchObject({
      address: 'http://y',
      auth: { password: 'secret' },
    })
    w.unmount()
  })
})
