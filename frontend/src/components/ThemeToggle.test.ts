import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { createAppI18n } from '@/i18n'
import { usePreferencesStore } from '@/stores/preferences'
import ThemeToggle from './ThemeToggle.vue'

describe('ThemeToggle', () => {
  it('marks the chosen theme and picks another', async () => {
    const pinia = createPinia()
    const w = mount(ThemeToggle, { global: { plugins: [pinia, createAppI18n('de')] } })
    const pressed = () => w.findAll('[aria-pressed="true"]').map((b) => b.text())
    expect(pressed()).toEqual(['System'])
    await w.findAll('button')[2]!.trigger('click')
    expect(pressed()).toEqual(['Dunkel'])
    expect(usePreferencesStore(pinia).theme).toBe('dark')
  })
})
