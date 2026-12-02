import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createAppI18n } from '@/i18n'
import MoreMenu from './MoreMenu.vue'

const blank = { template: '<div />' }

async function menu() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/', '/devices', '/status', '/settings', '/login'].map((path) => ({
      path,
      component: blank,
    })),
  })
  await router.push('/')
  const w = mount(MoreMenu, {
    global: {
      plugins: [router, createPinia(), createAppI18n('de')],
      stubs: { StatusCard: true },
    },
  })
  return { w, router }
}

describe('MoreMenu', () => {
  it('opens with the pages and closes with its button', async () => {
    const { w } = await menu()
    expect(w.find('dialog a').exists()).toBe(false)
    await w.get('[aria-haspopup="dialog"]').trigger('click')
    expect(w.findAll('dialog a').map((a) => a.text())).toEqual([
      'Geräte',
      'Status',
      'Einstellungen',
    ])
    await w.get('[aria-label="Schließen"]').trigger('click')
    expect(w.find('dialog a').exists()).toBe(false)
  })

  it('closes on a click beside it and after navigation, and stays marked on its pages', async () => {
    const { w, router } = await menu()
    const trigger = w.get('[aria-haspopup="dialog"]')
    await trigger.trigger('click')
    await w.get('dialog').trigger('click')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    await trigger.trigger('click')
    await router.push('/status')
    await flushPromises()
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(trigger.classes()).toContain('toggle-on')
  })
})
