import { mount } from '@vue/test-utils'
import { BatteryMedium, Sun, Zap } from '@lucide/vue'
import { describe, expect, it } from 'vitest'
import SegmentBar from '@/components/SegmentBar.vue'
import StatTile from '@/components/StatTile.vue'
import { createAppI18n } from '@/i18n'
import SplitBar from '@/reports/SplitBar.vue'
import DaySplit from '@/day/DaySplit.vue'

describe('stacked bars', () => {
  it('draw one icon per part with energy in the day view', () => {
    const parts = [
      { name: 'PV', value: 5, token: 'pv', icon: Sun },
      { name: 'Bat', value: 0, token: 'battery', icon: BatteryMedium },
      { name: 'Grid', value: 1, token: 'grid', icon: Zap },
    ]
    const w = mount(DaySplit, { props: { title: 'From', total: 6, parts, lang: 'de' } })
    expect(w.getComponent(SegmentBar).findAll('svg')).toHaveLength(2)
  })

  it('draw one icon per part with a share in the reports', () => {
    const part = (label: string, pct: number, icon: typeof Sun) => ({
      label,
      color: 'var(--pv)',
      kwh: pct,
      pct,
      icon,
    })
    const w = mount(SplitBar, {
      props: { title: 'From', parts: [part('a', 100, Sun), part('b', 0, Zap)] },
      global: { plugins: [createAppI18n('de')] },
    })
    expect(w.getComponent(SegmentBar).findAll('svg')).toHaveLength(1)
  })

  it('are buttons only where a segment has a name', () => {
    const segments = [
      { key: 'a', share: 1, color: 'red', icon: Sun, label: 'PV 1 W' },
      { key: 'b', share: 1, color: 'red', icon: Zap },
    ]
    const w = mount(SegmentBar, { props: { segments } })
    expect(w.findAll('button')).toHaveLength(1)
    expect(w.findAll('span')).toHaveLength(1)
  })
})

describe('StatTile', () => {
  const tile = (value: string, meter?: number) =>
    mount(StatTile, { props: { label: 'x', value, icon: Sun, token: 'pv', meter } })

  it('splits the unit off and keeps a missing value whole', () => {
    expect(tile('6,5\u00a0kWh').get('p:last-of-type span').text()).toBe('kWh')
    expect(tile('–').get('p:last-of-type').text()).toBe('–')
  })

  it('keeps the meter between 0 and 100 %', () => {
    expect(tile('120\u00a0%', 120).html()).toContain('width: 100%')
    expect(tile('-1\u00a0%', -1).html()).toContain('width: 0%')
  })
})
