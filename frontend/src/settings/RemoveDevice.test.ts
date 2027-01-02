import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createAppI18n } from '@/i18n'
import RemoveDevice from './RemoveDevice.vue'

const remove = (meters: string[]) =>
  mount(RemoveDevice, {
    props: { device: 'wr1', meters },
    global: { plugins: [createAppI18n('en')] },
  })

describe('RemoveDevice', () => {
  it('names what stops before it removes anything', async () => {
    const w = remove(['Roof', 'battery'])
    await w.get('button').trigger('click')
    expect(w.text()).toContain('Recording stops for: Roof, battery.')
    expect(w.emitted('confirm')).toBeUndefined()
    await w.findAll('button')[1]!.trigger('click')
    expect(w.emitted('confirm')).toHaveLength(1)
  })

  it('removes nothing on cancel', async () => {
    const w = remove([])
    await w.get('button').trigger('click')
    expect(w.find('ul').exists()).toBe(false)
    await w.findAll('button')[0]!.trigger('click')
    await flushPromises()
    expect(w.findAll('button')).toHaveLength(1)
    expect(w.emitted('confirm')).toBeUndefined()
  })
})
