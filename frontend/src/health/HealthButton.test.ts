import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SiteModel } from '@/api/types'
import { createAppI18n } from '@/i18n'
import { useSiteStore } from '@/stores/site'
import HealthButton from './HealthButton.vue'

const answers: Record<string, unknown> = {
  quality: {
    slots: 4,
    series: [{ meter: 'grid', channel: 'energy_in', measured: 2, estimated: 1, missing: 1 }],
  },
  devices: {
    devices: [
      { id: 'wr1', state: 'online', last_poll: { at: '2026-11-19T12:42:05Z', took_ms: 3, ok: true } },
      { id: 'warp', state: 'offline', last_poll: null },
    ],
  },
}

afterEach(() => vi.unstubAllGlobals())

describe('HealthButton', () => {
  it('shows the share and the details of the days on screen', async () => {
    const fetched: string[] = []
    vi.stubGlobal('fetch', (url: string) => {
      fetched.push(url)
      const body = url.includes('/quality') ? answers.quality : answers.devices
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    const pinia = createPinia()
    setActivePinia(pinia)
    useSiteStore().model = {
      tz: 'Europe/Berlin',
      meters: [{ id: 'grid', label: 'Netz' }],
      devices: [{ state: 'online' }, { state: 'offline' }],
    } as unknown as SiteModel
    const w = mount(HealthButton, {
      props: { range: { from: '2026-11-18', to: '2026-11-18' } },
      global: { plugins: [pinia, createAppI18n('de')] },
    })
    await flushPromises()
    expect(fetched).toEqual(['/api/v1/quality?from=2026-11-18&to=2026-11-18'])
    const button = w.get('[aria-haspopup="dialog"]')
    // The popover opens under the button, not at the window edge.
    button.element.getBoundingClientRect = () => ({ bottom: 56, right: 700 }) as DOMRect
    vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(1000)
    expect(button.text()).toBe('75 %')
    expect(button.attributes('aria-label')).toBe('Datenqualität: 75 %, Lückenhaft')

    await button.trigger('click')
    await flushPromises()
    expect(w.get('dialog').attributes('style')).toContain('--top: 62px; --right: 300px')
    const text = w.get('dialog').text()
    expect(text).toMatch(/Netz15\smin fehlen · 15\smin geschätzt/)
    expect(text).toContain('1 von 2 online')
    expect(text).toContain('Offline')
    expect(text).toContain('13:42:05')
    await w.get('[aria-label="Schließen"]').trigger('click')
    expect(w.find('dialog h2').exists()).toBe(false)
  })
})
