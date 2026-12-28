<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { BatteryMedium, House, Plug, Sun, Zap } from '@lucide/vue'
import { figureLook } from '@/components/figureLook'
import StatTile from '@/components/StatTile.vue'
import Card from '@/components/Card.vue'
import { useChart } from '@/charts/useChart'
import type { EnergySeries, GaugeSeries, SiteModel } from '@/api/types'
import { numberOf } from '@/energy/rows'
import { formatEnergy, formatNumber, formatPercent, formatPower, missing, type Lang } from '@/format'
import DaySplit from './DaySplit.vue'
import {
  cumulative,
  dayFacts,
  elapsedSlots,
  energySlots,
  firstGap,
  gridCharge,
  hourlySources,
  hourOfSlot,
  lastSlotOfHour,
  pvSplit,
  sources,
  type Peak,
  type Totals,
} from './energy'
import { cumulativeOption, sourcesOption, type EnergyLine } from './energyOption'

const props = defineProps<{
  site: SiteModel
  buckets: Record<string, EnergySeries>
  sums: Record<string, EnergySeries>
  soc: GaugeSeries | undefined
  summary: string
}>()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const has = (name: string) => props.site.site_series.includes(name)
const hasPV = computed(() => has('site/pv'))
const hasBattery = computed(() => has('site/battery_in'))
const sum = (name: string) => numberOf(props.sums[name]?.values[0])

const slots = computed(() => energySlots(props.buckets))
const tiles = computed(() => {
  const energy = (name: string, label: string, look: keyof typeof figureLook) => ({
    label,
    ...figureLook[look],
    value: formatEnergy(sum(name), lang.value),
    meter: null,
  })
  const percent = (name: string, label: string, look: keyof typeof figureLook) => {
    const v = sum(name)
    const value = v === null ? missing : formatPercent(v, lang.value)
    return { label, ...figureLook[look], value, meter: v }
  }
  const self = percent('site/self_consumption', t('energy.selfConsumption'), 'self_consumption')
  return [
    ...(hasPV.value ? [energy('site/pv', t('energy.pv'), 'pv')] : []),
    energy('site/consumption', t('energy.consumption'), 'consumption'),
    percent('site/self_sufficiency', t('energy.selfSufficiency'), 'self_sufficiency'),
    ...(hasPV.value ? [self] : []),
  ]
})

const lines = computed<EnergyLine[]>(() => {
  const all = [
    { field: 'pv', series: 'site/pv', name: t('energy.pv'), token: 'pv' },
    { field: 'consumption', series: 'site/consumption', name: t('energy.consumption'), token: 'home' },
    { field: 'gridIn', series: 'site/grid_in', name: t('energy.gridIn'), token: 'grid' },
    { field: 'gridOut', series: 'site/grid_out', name: t('energy.gridOut'), token: 'ink-2' },
  ] as const
  return all
    .filter((l) => has(l.series) || l.field === 'consumption')
    .map((l) => ({ name: l.name, token: l.token, data: cumulative(slots.value, l.field) }))
})
const gap = computed(() => firstGap(slots.value))
const times = computed(() => slots.value.map((s) => s.time))
const partNames = computed(() => ({
  solar: t('day.solar'),
  battery: t('roles.battery'),
  grid: t('roles.grid'),
}))
const text = computed(() => ({ lang: lang.value, noData: t('trend.noData') }))

const curveEl = ref<HTMLElement | null>(null)
const hourEl = ref<HTMLElement | null>(null)
// The charts differ in their categories (quarter hours, hours): linked by time.
const curve = useChart(
  curveEl,
  (tk, a) =>
    slots.value.length ? cumulativeOption(times.value, lines.value, tk, text.value, a) : null,
  { onPoint: (i) => hourly.showAt(i === null ? null : hourOfSlot(times.value, i)) },
)
const hourly = useChart(
  hourEl,
  (tk, a) =>
    slots.value.length
      ? sourcesOption(hourlySources(slots.value), partNames.value, tk, text.value, a)
      : null,
  { onPoint: (i) => curve.showAt(i === null ? null : lastSlotOfHour(times.value, i)) },
)

/** Day totals; a site without PV or battery has 0 there, any other gap hides the splits. */
const totals = computed<Totals | null>(() => {
  const need = (name: string) => (has(name) || name === 'site/consumption' ? sum(name) : 0)
  const v = {
    pv: need('site/pv'),
    consumption: need('site/consumption'),
    gridIn: need('site/grid_in'),
    gridOut: need('site/grid_out'),
    charge: need('site/battery_in'),
    discharge: need('site/battery_out'),
  }
  return Object.values(v).includes(null) ? null : (v as Totals)
})
const bought = computed(() =>
  totals.value ? gridCharge(slots.value, totals.value, elapsedSlots(slots.value)) : 0,
)
const from = computed(() => {
  if (!totals.value) return null
  const p = sources(totals.value, bought.value)
  return [
    ...(hasPV.value ? [{ name: t('day.solar'), value: p.solar, token: 'pv', icon: Sun }] : []),
    ...(hasBattery.value ? [{ name: t('roles.battery'), value: p.battery, token: 'battery', icon: BatteryMedium }] : []),
    { name: t('roles.grid'), value: p.grid, token: 'grid', icon: Zap },
  ]
})
const to = computed(() => {
  if (!totals.value || !hasPV.value) return null
  const p = pvSplit(totals.value, bought.value)
  return [
    { name: t('day.usedDirectly'), value: p.solar, token: 'home', icon: House },
    ...(hasBattery.value ? [{ name: t('day.charged'), value: p.battery, token: 'battery', icon: BatteryMedium }] : []),
    { name: t('energy.gridOut'), value: p.grid, token: 'grid', icon: Plug },
  ]
})

const facts = computed(() => {
  const f = dayFacts(props.site, slots.value, props.soc, sum('site/battery_out'))
  const peak = (p: Peak | null) => (p ? `${formatPower(p.watts, lang.value)} · ${p.time}` : missing)
  const out: { name: string; value: string }[] = []
  if (hasPV.value) out.push({ name: t('day.pvPeak'), value: peak(f.pvPeak) })
  out.push({ name: t('day.usePeak'), value: peak(f.usePeak) })
  if (f.socRange) {
    const range = `${formatNumber(f.socRange.min, lang.value)} – ${formatPercent(f.socRange.max, lang.value)}`
    out.push({ name: t('day.socRange'), value: range })
  }
  if (f.cycles !== null) out.push({ name: t('day.cycles'), value: formatNumber(f.cycles, lang.value, 2) })
  out.push({ name: t('day.baseLoad'), value: formatPower(f.baseLoad, lang.value) })
  return out
})
</script>

<template>
  <div class="flex flex-col gap-3">
    <div class="grid grid-cols-2 gap-3 min-[1024px]:grid-cols-4">
      <StatTile v-for="tile in tiles" :key="tile.label" v-bind="tile" />
    </div>
    <!-- One card for the charts and one beside it, as in the power view. -->
    <div class="grid grid-cols-1 gap-4 min-[1024px]:grid-cols-[minmax(0,1fr)_clamp(18rem,32%,23rem)]">
      <Card class="min-w-0">
        <p v-if="curve.failed.value" class="text-sm text-ink-2">{{ t('errors.unknown') }}</p>
        <div class="flex items-baseline justify-between gap-2">
          <h2 class="font-semibold">{{ t('day.cumulativeTitle') }}</h2>
          <span class="text-xs text-ink-2">kWh</span>
        </div>
        <ul class="mt-2 flex flex-wrap gap-x-4 text-xs text-ink-2">
          <li v-for="l in lines" :key="l.name" class="flex items-center gap-1.5">
            <span class="size-2 rounded-full" :style="{ background: `var(--${l.token})` }" />
            {{ l.name }}
          </li>
        </ul>
        <div ref="curveEl" class="mt-2 h-64 w-full" role="img" :aria-label="summary" />
        <p v-if="gap" class="mt-2 text-xs text-ink-2">{{ t('day.cumulativeGap', { time: gap }) }}</p>
        <div class="mt-4 border-t border-line pt-4">
          <div class="flex flex-wrap items-baseline justify-between gap-2">
            <h2 class="font-semibold">{{ t('day.hourlyTitle') }}</h2>
            <ul class="flex gap-x-4 text-xs text-ink-2">
              <li v-for="p in from ?? []" :key="p.name" class="flex items-center gap-1.5">
                <span class="size-2 rounded-full" :style="{ background: `var(--${p.token})` }" />
                {{ p.name }}
              </li>
              <li>kWh</li>
            </ul>
          </div>
          <div ref="hourEl" class="mt-2 h-44 w-full" role="img" :aria-label="t('day.hourlyTitle')" />
        </div>
      </Card>
      <Card class="min-w-0">
        <div v-if="totals && from" class="mb-4 flex flex-col gap-5 border-b border-line pb-4">
          <DaySplit :title="t('day.from')" :total="totals.consumption" :parts="from" :lang="lang" />
          <DaySplit v-if="to" :title="t('day.to')" :total="totals.pv" :parts="to" :lang="lang" />
        </div>
        <h2 class="mb-3 text-lg font-semibold">{{ t('day.facts') }}</h2>
        <dl class="flex flex-col text-sm">
          <div
            v-for="f in facts"
            :key="f.name"
            class="flex min-h-11 items-center justify-between gap-2 border-t border-line first:border-t-0"
          >
            <dt>{{ f.name }}</dt>
            <dd class="whitespace-nowrap font-semibold tabular-nums">{{ f.value }}</dd>
          </div>
        </dl>
      </Card>
    </div>
  </div>
</template>
