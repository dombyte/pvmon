// Which energy series the overview shows for a site (spec 11.3, 11.4): pure, driven by
// the site model only.
import type { EnergyValue, SiteModel } from '@/api/types'
import { categoryToken } from '@/charts/tokens'

type RowColor = 'pv' | 'home' | 'grid' | 'battery' | 'ev' | 'heatpump' | 'heater' | 'other' | 'neutral'

export interface EnergyRow {
  name: string
  /** i18n key of the label; loadpoints use roles.<category> with a count. */
  labelKey: string
  color: RowColor
  ratio: boolean
  /** Only a removed meter has it: the row shows when a period has its energy. */
  removed?: boolean
}

const loadpointPrefix = 'site/loadpoints/'
const removedLooks: Record<string, readonly [string, RowColor]> = {
  'site/pv': ['energy.pv', 'pv'],
  'site/battery_in': ['energy.batteryIn', 'battery'],
  'site/battery_out': ['energy.batteryOut', 'battery'],
}

/** Table rows in display order, only for what the site has. */
export function energyRows(site: SiteModel): EnergyRow[] {
  const has = new Set(site.site_series)
  const row = (name: string, labelKey: string, color: RowColor, ratio = false): EnergyRow => ({
    name,
    labelKey,
    color,
    ratio,
  })
  const out: EnergyRow[] = []
  if (has.has('site/pv')) out.push(row('site/pv', 'energy.pv', 'pv'))
  out.push(row('site/consumption', 'energy.consumption', 'home'))
  out.push(row('site/grid_in', 'energy.gridIn', 'grid'))
  out.push(row('site/grid_out', 'energy.gridOut', 'grid'))
  if (has.has('site/battery_in')) {
    out.push(row('site/battery_in', 'energy.batteryIn', 'battery'))
    out.push(row('site/battery_out', 'energy.batteryOut', 'battery'))
  }
  const loadpoints = site.site_series.filter((s) => s.startsWith(loadpointPrefix))
  // Without loadpoints the house equals the consumption.
  if (loadpoints.length) out.push(row('site/house_rest', 'roles.house', 'home'))
  for (const name of loadpoints) {
    const cat = name.slice(loadpointPrefix.length)
    out.push(row(name, `roles.${cat}`, categoryToken(cat)))
  }
  out.push(row('site/self_sufficiency', 'energy.selfSufficiency', 'neutral', true))
  if (has.has('site/pv')) {
    out.push(row('site/self_consumption', 'energy.selfConsumption', 'neutral', true))
  }
  return [...out, ...removedRows(site)]
}

/** PV, battery and loadpoints that only removed meters have. */
function removedRows(site: SiteModel): EnergyRow[] {
  return site.past_series.flatMap((name) => {
    const fixed = removedLooks[name]
    const cat = name.startsWith(loadpointPrefix) ? name.slice(loadpointPrefix.length) : null
    const look = fixed ?? (cat && ([`roles.${cat}`, categoryToken(cat)] as const))
    return look ? [{ name, labelKey: look[0], color: look[1], ratio: false, removed: true }] : []
  })
}

/** The number of a value: Wh or percent, null when missing. */
/**
 * Incomplete days of the values that have a number, sorted and unique. A value without
 * a number is a gap on its own and adds nothing here.
 */
export function missingDays(values: (EnergyValue | undefined)[]): string[] {
  const days = new Set<string>()
  for (const v of values) if (numberOf(v) !== null) for (const d of v?.missing ?? []) days.add(d)
  return [...days].sort()
}

export function numberOf(v: EnergyValue | undefined): number | null {
  if (!v) return null
  return v.wh ?? v.pct ?? null
}
