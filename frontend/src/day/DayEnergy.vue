<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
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
  const energy = (name: string) => formatEnergy(sum(name), lang.value)
  const percent = (name: string) => {
    const v = sum(name)
    return v === null ? missing : formatPercent(v, lang.value)
  }
  const pv = [
    { name: t('energy.pv'), token: 'pv', value: energy('site/pv') },
    { name: t('energy.selfConsumption'), token: 'ink-2', value: percent('site/self_consumption') },
  ]
  return [
    ...(hasPV.value ? pv.slice(0, 1) : []),
    { name: t('energy.consumption'), token: 'home', value: energy('site/consumption') },
    { name: t('energy.selfSufficiency'), token: 'ink-2', value: percent('site/self_sufficiency') },
    ...(hasPV.value ? pv.slice(1) : []),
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
const curve = useChart(curveEl, (tk, a) =>
  slots.value.length ? cumulativeOption(times.value, lines.value, tk, text.value, a) : null,
)
useChart(hourEl, (tk, a) =>
  slots.value.length
    ? sourcesOption(hourlySources(slots.value), partNames.value, tk, text.value, a)
    : null,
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
    ...(hasPV.value ? [{ name: t('day.solar'), value: p.solar, token: 'pv' }] : []),
    ...(hasBattery.value ? [{ name: t('roles.battery'), value: p.battery, token: 'battery' }] : []),
    { name: t('roles.grid'), value: p.grid, token: 'grid' },
  ]
})
const to = computed(() => {
  if (!totals.value || !hasPV.value) return null
  const p = pvSplit(totals.value, bought.value)
  return [
    { name: t('day.usedDirectly'), value: p.solar, token: 'home' },
    ...(hasBattery.value ? [{ name: t('day.charged'), value: p.battery, token: 'battery' }] : []),
    { name: t('energy.gridOut'), value: p.grid, token: 'grid' },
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
      <Card v-for="tile in tiles" :key="tile.name">
        <p class="flex items-center gap-1.5 text-sm text-ink-2">
          <span class="size-2 rounded-full" :style="{ background: `var(--${tile.token})` }" />
          {{ tile.name }}
        </p>
        <p class="text-xl font-semibold tabular-nums">{{ tile.value }}</p>
      </Card>
    </div>
    <div class="grid grid-cols-1 items-start gap-3 min-[1024px]:grid-cols-[minmax(0,1fr)_320px]">
      <div class="flex min-w-0 flex-col gap-3">
        <Card>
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
        </Card>
        <Card>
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
        </Card>
      </div>
      <div class="flex flex-col gap-3">
        <Card v-if="totals && from">
          <div class="flex flex-col gap-5">
            <DaySplit :title="t('day.from')" :total="totals.consumption" :parts="from" :lang="lang" />
            <DaySplit v-if="to" :title="t('day.to')" :total="totals.pv" :parts="to" :lang="lang" />
          </div>
        </Card>
        <Card :title="t('day.facts')">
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
  </div>
</template>
