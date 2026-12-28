import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { putSettings } from '@/api/client'
import { createAppI18n } from '@/i18n'
import GeneralSettings from './GeneralSettings.vue'

vi.mock('@/api/client', () => ({ putSettings: vi.fn(() => Promise.resolve()) }))

describe('GeneralSettings', () => {
  afterEach(() => vi.clearAllMocks())

  it('asks a second time before a shorter retention is saved', async () => {
    const w = mount(GeneralSettings, {
      props: {
        title: 'Data',
        settings: { 'storage.retention': { value: '10y', locked: false, stored: true } },
        keys: ['storage.retention'],
      },
      global: { plugins: [createPinia(), createAppI18n('en')] },
    })
    const year = w.findAll('button').find((b) => b.text() === '1 year')!
    await year.trigger('click')
    await w.get('form').trigger('submit')
    expect(putSettings).not.toHaveBeenCalled()
    expect(w.get('button[type=submit]').text()).toContain('Delete data before')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(putSettings).toHaveBeenCalledWith({ 'storage.retention': '1y' })
  })
})
