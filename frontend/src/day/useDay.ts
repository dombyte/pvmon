import { computed, type Ref } from 'vue'
import { fetchGauge } from '@/api/client'
import type { GaugeSeries, SiteModel } from '@/api/types'
import { usePolled } from '@/composables/usePolled'
import { refreshMs, useEnergy } from '@/energy/useEnergy'
import { addDays, type LocalDate } from '@/format/localdate'
import { dayRequest, daySlots, type DayRequest } from './model'

/** Consumed energy of the splittable loadpoint meters that count one. */
const meterSums = (site: SiteModel, req: DayRequest) =>
  req.meters
    .map((m) => `${m.id}/energy_in`)
    .filter((n) => site.meters.some((m) => m.series.includes(n)))

/**
 * Sums of the day card: energies, house, loadpoints (also per meter) and the ratios
 * (self-consumption only with PV).
 */
const daySums = (site: SiteModel, req: DayRequest) => [
  ...meterSums(site, req),
  ...[
    'site/pv',
    'site/consumption',
    'site/house_rest',
    ...req.categories.map((c) => `site/loadpoints/${c}`),
    'site/grid_in',
    'site/grid_out',
    'site/battery_in',
    'site/battery_out',
  ].filter((n) => site.site_series.includes(n)),
  'site/self_sufficiency',
  ...(site.site_series.includes('site/pv') ? ['site/self_consumption'] : []),
]

/** Everything the day view shows for one local date (refreshed while it is today). */
export function useDay(
  site: Ref<SiteModel | null>,
  date: Ref<LocalDate>,
  today: Ref<LocalDate>,
) {
  // Yesterday too: its last slot was still running at the last poll before midnight.
  const changing = () => date.value >= addDays(today.value, -1)
  const req = computed(() => (site.value ? dayRequest(site.value) : null))
  const buckets = useEnergy(() =>
    req.value && date.value
      ? { series: req.value.energy, level: 'bucket', from: date.value, to: date.value }
      : null,
    changing,
  )
  const sums = useEnergy(() =>
    site.value && req.value && date.value
      ? {
          series: daySums(site.value, req.value),
          level: 'day',
          from: date.value,
          to: date.value,
        }
      : null,
    changing,
  )
  const gauge = usePolled(
    () =>
      req.value && req.value.gauge.length > 0 && date.value
        ? { series: req.value.gauge, from: date.value, to: date.value }
        : null,
    fetchGauge,
    refreshMs,
    changing,
  )
  const gauges = computed<Record<string, GaugeSeries>>(() =>
    Object.fromEntries((gauge.data.value?.series ?? []).map((s) => [s.name, s])),
  )
  const slots = computed(() =>
    req.value ? daySlots(buckets.series.value, gauges.value, req.value) : [],
  )
  const error = computed(() => buckets.error.value ?? sums.error.value ?? gauge.error.value)
  const soc = computed(() => gauges.value['site/soc'])
  return { req, slots, buckets: buckets.series, soc, sums: sums.series, error }
}
