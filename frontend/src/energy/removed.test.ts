import { describe, expect, it } from 'vitest'
import type { SiteModel } from '@/api/types'
import { energyRows } from './rows'

describe('rows of removed meters', () => {
  it('adds the battery and the heat pump that the site had', () => {
    const site = {
      site_series: [],
      past_series: ['site/battery_in', 'site/loadpoints/heatpump', 'site/soc'],
    } as unknown as SiteModel
    const removed = energyRows(site).filter((r) => r.removed)
    expect(removed.map((r) => [r.name, r.labelKey])).toEqual([
      ['site/battery_in', 'energy.batteryIn'],
      ['site/loadpoints/heatpump', 'roles.heatpump'],
    ])
  })
})
