import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { Sun } from '@lucide/vue'
import DaySplit from './DaySplit.vue'

const render = (value: number) =>
  mount(DaySplit, {
    props: { title: 'Woher', total: value, parts: [{ name: 'Netz', value, token: 'grid', icon: Sun }], lang: 'de' },
  }).find('dd').text()

describe('DaySplit', () => {
  it('shows the share of a part', () => {
    expect(render(1000)).toContain('· 100')
  })

  it('leaves no separator behind when nothing was used yet', () => {
    expect(render(0)).not.toContain('·')
  })
})
