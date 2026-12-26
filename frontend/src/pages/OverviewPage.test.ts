import { shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { computed, nextTick, ref } from 'vue'
import { createAppI18n } from '@/i18n'
import Breakdown from '@/overview/Breakdown.vue'
import { r4 } from '@/overview/fixtures'
import PowerNow from '@/overview/PowerNow.vue'
import { useSiteStore } from '@/stores/site'
import OverviewPage from './OverviewPage.vue'

const values = ref<Record<string, { value: number }>>({})
vi.mock('@/live/useSubscription', () => ({
  useSubscription: () => ({ values: computed(() => values.value) }),
}))
vi.mock('@/layout/mode', () => ({ useLayout: () => ({ phone: computed(() => true) }) }))
vi.mock('@/api/client', async (actual) => ({
  ...(await actual<object>()),
  fetchEnergy: () => new Promise(() => {}),
}))

const battery = (charge: number) => ({
  'site/battery_in.power': { value: charge },
  'site/battery_out.power': { value: 0 },
})

describe('OverviewPage', () => {
  it('keeps the open breakdown on the live, signed node', async () => {
    setActivePinia(createPinia())
    useSiteStore().model = r4
    values.value = battery(600)
    const w = shallowMount(OverviewPage, {
      global: {
        plugins: [createAppI18n('en')],
        stubs: { Page: { template: '<div><slot /></div>' }, RouterLink: true },
      },
    })
    // The "To" row of the phone card hands out the magnitude.
    w.findComponent(PowerNow).vm.$emit('select', { kind: 'battery', power: 600 })
    await nextTick()
    const shown = () => w.findComponent(Breakdown).props('node')?.power
    expect(shown()).toBe(-600)
    values.value = battery(200)
    await nextTick()
    expect(shown()).toBe(-200)
  })
})
