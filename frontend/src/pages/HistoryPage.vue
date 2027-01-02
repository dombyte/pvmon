<script setup lang="ts">
import { useResizeObserver } from '@/composables/useResizeObserver'
import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Card from '@/components/Card.vue'
import { figureLook } from '@/components/figureLook'
import StatTile from '@/components/StatTile.vue'
import Page from '@/components/Page.vue'
import Marker from '@/energy/Marker.vue'
import SeriesChips from '@/components/SeriesChips.vue'
import type { EChartsCoreOption } from 'echarts/core'
import type { Tokens } from '@/charts/tokens'
import { useChart } from '@/charts/useChart'
import { useEnergy } from '@/energy/useEnergy'
import { formatDayList, formatEnergy, formatPercent, missing, type Lang } from '@/format'
import { useToday } from '@/composables/useToday'
import { axisOption, historyOption, ratioOption, splitKeys, type HistoryText } from '@/history/historyOption'
import { axisLabel, periodTitle, rangeLabel } from '@/history/labels'
import {
  chipKeys,
  historyKeys,
  historyRatios,
  historySeries,
  historySeriesName,
  keysWithData,
  periodPoints,
  rangeSum,
  removedKeys,
  tokenOf,
  type HistoryKey,
  type Ratio,
} from '@/history/points'
import { bounds, periodLastDay, type Granularity } from '@/history/range'
import RangePicker from '@/history/RangePicker.vue'
import { useHistoryRange } from '@/history/useHistoryRange'
import { useLayout } from '@/layout/mode'
import { useSiteStore } from '@/stores/site'

const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const site = useSiteStore()
const { phone } = useLayout()

const today = useToday(() => site.model?.tz)
const { range, custom, setGranularity, setLength, setCustom, move } = useHistoryRange(today)
const siteKeys = computed(() => (site.model ? historyKeys(site.model) : []))
const removed = computed(() => (site.model ? removedKeys(site.model) : []))
const { series, error } = useEnergy(() =>
  site.model && range.value
    ? { series: historySeries(site.model), level: range.value.gran, ...bounds(range.value) }
    : null,
)
const points = computed(() => (range.value ? periodPoints(series.value, range.value) : []))
const keys = computed(() => keysWithData(siteKeys.value, removed.value, points.value))
const sum = computed(() => rangeSum(points.value, keys.value, today.value))

const hidden = ref(new Set<HistoryKey>())
const visible = computed(() => keys.value.filter((k) => !hidden.value.has(k)))
function toggle(k: HistoryKey): void {
  const next = new Set(hidden.value)
  if (next.has(k)) next.delete(k)
  // The energy chart keeps its last series: an empty chart has nothing to scale or show.
  else if (splitKeys(visible.value.filter((v) => v !== k)).main.length > 0) next.add(k)
  hidden.value = next
}

const chipViews = computed(() =>
  chipKeys(keys.value).map((k) => ({
    id: k,
    name: names.value[k],
    token: tokenOf[k],
    off: hidden.value.has(k),
  })),
)

/** Selected period; a new range selects its newest one. */
const selected = ref<number | null>(null)
watch(range, () => (selected.value = null), { deep: true })
/** A second pick of the selected period clears it. */
function pick(i: number, show: (index: number) => void): void {
  if (selected.value === i) return clear()
  selected.value = i
  // The redraw of the selection drops the tooltip of the tap: show it again after that.
  setTimeout(() => show(i))
}
function clear(): void {
  selected.value = null
  // The tooltip of the tap opens after this handler, so close it later.
  setTimeout(() => hideTips.forEach((hide) => hide(null)))
}
function escape(e: KeyboardEvent): void {
  // An open sheet or list takes the key for itself.
  if (e.key !== 'Escape' || e.defaultPrevented || document.querySelector('dialog[open]')) return
  if (selected.value !== null) clear()
}
document.addEventListener('keydown', escape)
onScopeDispose(() => document.removeEventListener('keydown', escape))
const current = computed(() => points.value[selected.value ?? points.value.length - 1] ?? null)

const plainNames = computed<Record<HistoryKey, string>>(() => ({
  pv: t('energy.pv'),
  consumption: t('energy.consumption'),
  house: t('roles.house'),
  wallbox: t('roles.wallbox'),
  heatpump: t('roles.heatpump'),
  heater: t('roles.heater'),
  other: t('roles.other'),
  gridIn: t('energy.gridIn'),
  gridOut: t('energy.gridOut'),
}))
const names = computed(() => {
  const out = { ...plainNames.value }
  for (const k of removed.value) out[k] = t('energy.removedMeter', { name: out[k] })
  return out
})
const gran = computed<Granularity>(() => range.value?.gran ?? 'day')
/** Minimum width per bar slot (spec 11.7); wider ranges scroll, starting at the newest. */
const slotPx: Record<Granularity, number> = { day: 18, month: 24, year: 40 }
const needed = computed(() => points.value.length * slotPx[gran.value])
const minWidth = computed(() => `${needed.value}px`)
// Scrolls to the newest period once the plot has its new width: any earlier, the scroll
// stops at the end of the old one.
const scroller = ref<HTMLElement | null>(null)
const plot = ref<HTMLElement | null>(null)
useResizeObserver(plot, () => scroller.value?.scrollTo({ left: scroller.value.scrollWidth }))
const newest = computed(() => {
  if (gran.value === 'day') return t('history.newest.day')
  return gran.value === 'month' ? t('history.newest.month') : t('history.newest.year')
})
const text = computed<HistoryText>(() => ({
  lang: lang.value,
  names: names.value,
  noData: t('trend.noData'),
  incomplete: (days) => t('energy.incomplete', { days: formatDayList(days, lang.value) }),
  estimated: t('energy.estimated'),
  axis: (p) => axisLabel(gran.value, p.start, lang.value),
  title: (p) => periodTitle(gran.value, p.start, lang.value),
}))

const ratios = computed(() => (site.model ? historyRatios(site.model) : []))
const ratioNames = computed<Record<Ratio, string>>(() => ({
  selfSufficiency: t('energy.selfSufficiency'),
  selfConsumption: t('energy.selfConsumption'),
}))
const hideTips: ((index: null) => void)[] = []
/** A chart of the history and, beside it, the value axis that stays while it scrolls. */
function historyChart(
  el: Ref<HTMLElement | null>,
  axis: Ref<HTMLElement | null>,
  of: (tokens: Tokens, animate: boolean, picked: () => number | null) => EChartsCoreOption,
) {
  // The axis does not depend on the selection: a pick redraws the plot only.
  useChart(axis, (tokens) =>
    points.value.length ? axisOption(of(tokens, false, () => null)) : null,
  )
  const chart: ReturnType<typeof useChart> = useChart(
    el,
    // Only a chart that asks for the selection is redrawn by it, and loses its tooltip.
    (tokens, animate) =>
      points.value.length ? of(tokens, animate, () => selected.value) : null,
    { onSelect: (i) => pick(i, chart.showAt), group: 'history' },
  )
  hideTips.push(chart.showAt)
  return chart
}
const ratioEl = ref<HTMLElement | null>(null)
const ratioAxis = ref<HTMLElement | null>(null)
historyChart(ratioEl, ratioAxis, (tokens, animate) =>
  ratioOption(points.value, ratios.value, ratioNames.value, tokens, text.value, animate),
)

const bars = computed(() => splitKeys(visible.value))
const hasGrid = computed(() => splitKeys(keys.value).grid.length > 0)
function barChart(
  el: Ref<HTMLElement | null>,
  axis: Ref<HTMLElement | null>,
  of: () => HistoryKey[],
) {
  return historyChart(el, axis, (tokens, animate, picked) =>
    historyOption(points.value, of(), picked(), tokens, text.value, animate),
  )
}
const el = ref<HTMLElement | null>(null)
const mainAxis = ref<HTMLElement | null>(null)
const { failed } = barChart(el, mainAxis, () => bars.value.main)
const gridEl = ref<HTMLElement | null>(null)
const gridAxis = ref<HTMLElement | null>(null)
barChart(gridEl, gridAxis, () => bars.value.grid)

/** The period containing today is still running: no report yet. */
const running = computed(() => {
  const p = current.value
  return !!p && periodLastDay(gran.value, p.start, today.value) === today.value
})
const reportTo = computed(() => {
  const p = current.value
  if (!p || running.value) return null
  return { name: 'reports', query: { from: p.start, to: periodLastDay(gran.value, p.start, today.value) } }
})
const energy = (v: number | null) => formatEnergy(v, lang.value)
const percent = (v: number | null) => (v === null ? missing : formatPercent(v, lang.value))
const summary = computed(() =>
  range.value
    ? t('history.summary', {
        range: rangeLabel(range.value, lang.value),
        values: keys.value.map((k) => `${names.value[k]} ${energy(sum.value.values[k])}`).join(', '),
      })
    : '',
)
const ratioSummary = computed(() =>
  ratios.value.map((r) => `${ratioNames.value[r]} ${percent(sum.value[r])}`).join(', '),
)
/** The picked period as tiles: PV, consumption and the ratios; the other series as a list. */
const rest = computed(() => keys.value.filter((k) => k !== 'pv' && k !== 'consumption'))
const tiles = computed(() => {
  const p = current.value
  if (!p) return []
  const main = keys.value.flatMap((k) =>
    k === 'pv' || k === 'consumption'
      ? [{ label: names.value[k], ...figureLook[k], value: energy(p.values[k]), meter: null }]
      : [],
  )
  const look = {
    selfSufficiency: figureLook.self_sufficiency,
    selfConsumption: figureLook.self_consumption,
  }
  const shares = ratios.value.map((r) => ({
    label: ratioNames.value[r],
    ...look[r],
    value: percent(p[r]),
    meter: p[r],
  }))
  return [...main, ...shares]
})
</script>

<template>
  <Page :title="t('nav.history')" :range="range ? bounds(range) : undefined">
    <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
    <RangePicker
      v-if="range && site.model"
      :range="range"
      :today="today"
      :phone="phone"
      :custom="custom"
      :min="site.model.data_since ?? undefined"
      @granularity="setGranularity"
      @length="setLength"
      @custom="setCustom"
      @move="move"
    />
    <div
      v-if="range && site.model"
      class="grid grid-cols-1 gap-4 min-[1280px]:grid-cols-[minmax(0,1fr)_clamp(18rem,32%,23rem)]"
    >
      <Card class="flex min-w-0 flex-col">
        <SeriesChips
          class="mb-3"
          :chips="chipViews"
          @toggle="toggle($event as HistoryKey)"
        />
        <p v-if="failed" class="mt-3 text-sm text-ink-2">{{ t('errors.unknown') }}</p>
        <div
          ref="scroller"
          class="overflow-x-auto rounded-chip"
          tabindex="0"
          :aria-label="t('history.chart')"
        >
          <div ref="plot" :style="{ minWidth }">
            <div ref="mainAxis" class="sticky -left-px z-[1] -mb-64 h-64 w-[45px] bg-card-solid" aria-hidden="true" />
            <div ref="el" class="h-64 w-full" role="img" :aria-label="summary" />
          </div>
          <div v-if="hasGrid" v-show="bars.grid.length" :style="{ minWidth }">
            <h2 class="sticky left-0 w-fit pt-3 text-xs font-semibold text-ink-2">
              {{ t('day.gridTitle') }} · {{ names.gridIn }} ↑ · {{ names.gridOut }} ↓
            </h2>
            <div ref="gridAxis" class="sticky -left-px z-[1] -mb-32 h-32 w-[45px] bg-card-solid" aria-hidden="true" />
            <div ref="gridEl" class="h-32 w-full" role="img" :aria-label="summary" />
          </div>
          <div :style="{ minWidth }">
            <div class="sticky left-0 flex w-fit flex-wrap items-center gap-x-4 pt-3 text-xs text-ink-2">
              <span v-for="r in ratios" :key="r" class="flex items-center gap-1.5">
                <span
                  class="w-5 border-t-2 border-ink-2"
                  :class="{ 'border-dashed': r === 'selfConsumption' }"
                />
                {{ ratioNames[r] }}
              </span>
              <span>%</span>
            </div>
            <div ref="ratioAxis" class="sticky -left-px z-[1] -mb-36 h-36 w-[45px] bg-card-solid" aria-hidden="true" />
            <div ref="ratioEl" class="h-36 w-full" role="img" :aria-label="ratioSummary" />
          </div>
        </div>
        <p class="mt-2 text-xs text-ink-2">
          {{ phone ? t('history.hintTouch') : t('history.hint') }}
        </p>
      </Card>
      <Card :title="t('history.sum', { range: rangeLabel(range, lang) })">
        <dl class="flex flex-col">
          <div
            v-for="k in keys"
            :key="k"
            class="flex min-h-11 items-center justify-between border-t border-line first:border-t-0"
          >
            <dt class="flex items-center gap-2">
              <Marker :token="tokenOf[k]" :series="historySeriesName(k)" />
              {{ names[k] }}
            </dt>
            <dd class="font-semibold tabular-nums">{{ energy(sum.values[k]) }}</dd>
          </div>
          <div
            v-for="r in ratios"
            :key="r"
            class="flex min-h-11 items-center justify-between border-t border-line"
          >
            <dt class="flex items-center gap-2">
              {{ ratioNames[r] }}
            </dt>
            <dd class="font-semibold tabular-nums">{{ percent(sum[r]) }}</dd>
          </div>
        </dl>
        <p v-if="sum.empty" class="mt-1 text-xs text-ink-2">
          {{ t('history.empty', { n: sum.empty, total: sum.total }) }}
        </p>
      </Card>
      <Card v-if="current" class="col-span-full" aria-live="polite">
        <div class="mb-3 flex min-h-9 flex-wrap items-center justify-between gap-2">
          <h2 class="font-semibold">
            {{ periodTitle(gran, current.start, lang) }}
            <span v-if="selected === null" class="font-normal text-ink-2">
              · {{ newest }}
            </span>
            {{ ' ' }}
            <span v-if="running" class="font-normal text-ink-2">· {{ t('trend.running') }}</span>
          </h2>
          <button
            v-if="selected !== null"
            type="button"
            class="min-h-9 rounded-full bg-fill px-3 text-sm"
            @click="clear"
          >
            {{ t('history.clear') }}
          </button>
        </div>
        <div
          v-if="tiles.length"
          class="mb-3 grid grid-cols-2 gap-3 min-[1024px]:grid-cols-4"
        >
          <StatTile v-for="tile in tiles" :key="tile.label" v-bind="tile" />
        </div>
        <dl class="grid grid-cols-1 gap-x-4 gap-y-1 text-sm min-[400px]:grid-cols-2 min-[1024px]:grid-cols-4">
          <div v-for="k in rest" :key="k" class="flex items-center justify-between gap-2">
            <dt class="flex items-center gap-1.5 text-ink-2">
              <Marker :token="tokenOf[k]" :series="historySeriesName(k)" />
              {{ names[k] }}
            </dt>
            <dd class="font-semibold tabular-nums">{{ energy(current.values[k]) }}</dd>
          </div>
        </dl>
        <p v-if="current.missing.length" class="mt-1 text-xs text-ink-2">
          {{ t('energy.incomplete', { days: formatDayList(current.missing, lang) }) }}
        </p>
        <p v-if="current.estimated" class="mt-1 text-xs text-ink-2">{{ t('energy.estimatedNote') }}</p>
        <RouterLink v-if="reportTo" :to="reportTo" class="mt-2 inline-block text-sm text-accent underline">
          {{ t('history.openReport') }}
        </RouterLink>
      </Card>
      <div class="sr-only">
        <table>
          <caption>{{ summary }}</caption>
          <thead>
            <tr>
              <th scope="col">{{ t('history.colPeriod') }}</th>
              <th v-for="k in keys" :key="k" scope="col">{{ names[k] }}</th>
              <th v-for="r in ratios" :key="r" scope="col">{{ ratioNames[r] }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in points" :key="p.start">
              <th scope="row">{{ periodTitle(gran, p.start, lang) }}</th>
              <td v-for="k in keys" :key="k">{{ energy(p.values[k]) }}</td>
              <td v-for="r in ratios" :key="r">{{ percent(p[r]) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </Page>
</template>
