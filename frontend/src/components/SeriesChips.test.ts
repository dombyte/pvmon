import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import SeriesChips from './SeriesChips.vue'

describe('SeriesChips', () => {
  it('reports toggles and splits and marks hidden series', async () => {
    const w = mount(SeriesChips, {
      props: {
        chips: [
          { id: 'pv', name: 'PV', token: 'pv', off: true },
          {
            id: 'lp:wallbox',
            name: 'Wallbox',
            token: 'ev',
            off: false,
            split: { id: 'wallbox', label: 'Split', on: false },
          },
        ],
      },
    })
    const [pv, wallbox, split] = w.findAll('button')
    expect(pv!.attributes('aria-pressed')).toBe('false')
    await wallbox!.trigger('click')
    await split!.trigger('click')
    expect(w.emitted('toggle')).toEqual([['lp:wallbox']])
    expect(w.emitted('split')).toEqual([['wallbox']])
  })
})
