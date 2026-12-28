import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createAppI18n } from '@/i18n'
import Sheet from './Sheet.vue'

const show = (bottom: boolean) =>
  mount(Sheet, {
    props: { label: 'Zeitraum', bottom },
    slots: { default: '<p>content</p>' },
    global: { plugins: [createAppI18n('de')] },
    attachTo: document.body,
  })

describe('Sheet', () => {
  it('takes the focus itself and has content only while open', async () => {
    const w = show(false)
    const dialog = w.find('dialog')
    expect(dialog.attributes('autofocus')).toBeDefined()
    expect(dialog.attributes('tabindex')).toBe('-1')
    expect(w.text()).not.toContain('content')
    ;(w.vm as unknown as { show: () => void }).show()
    await w.vm.$nextTick()
    expect(w.text()).toContain('content')
    await w.find('button[aria-label="Schließen"]').trigger('click')
    await dialog.trigger('close')
    expect(w.text()).not.toContain('content')
    expect(w.emitted('close')).toBeTruthy()
    w.unmount()
  })

  it('is a bottom sheet with "Done" and no close button on phones', async () => {
    const w = show(true)
    ;(w.vm as unknown as { show: () => void }).show()
    await w.vm.$nextTick()
    expect(w.find('dialog').classes()).toContain('bottom-sheet')
    expect(w.find('button[aria-label="Schließen"]').exists()).toBe(false)
    expect(w.text()).toContain('Fertig')
    w.unmount()
  })
})
