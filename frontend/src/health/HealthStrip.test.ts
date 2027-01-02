import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchHealth } from '@/api/client'
import { createAppI18n } from '@/i18n'
import HealthStrip from './HealthStrip.vue'

vi.mock('@/api/client', async (load) => ({
  ...(await load<object>()),
  fetchHealth: vi.fn(() =>
    Promise.resolve({ components: [], devices: { wr1: 'offline', meter: 'offline' } }),
  ),
}))

describe('HealthStrip', () => {
  afterEach(() => vi.useRealTimers())

  it('warns at once, with the number of the others', async () => {
    vi.useFakeTimers()
    const w = mount(HealthStrip, {
      global: {
        plugins: [createPinia(), createAppI18n('en')],
        stubs: { RouterLink: RouterLinkStub },
      },
    })
    await flushPromises()
    expect(fetchHealth).toHaveBeenCalledTimes(1)
    expect(w.text()).toContain('meter does not answer')
    expect(w.text()).toContain('+1 more')
    vi.mocked(fetchHealth).mockRejectedValueOnce(new Error('down'))
    await vi.advanceTimersByTimeAsync(30_000)
    expect(w.text()).toBe('')
  })
})
