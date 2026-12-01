<script setup lang="ts">
// The data quality of the page, top right (spec 11.6): five rising bars that fill with the
// share of the expected 15-minute values, and a popover with the details.
import { RefreshCw, X } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { fetchDevices, fetchQuality } from '@/api/client'
import type { DeviceInfo, QualitySeries } from '@/api/types'
import { usePolled } from '@/composables/usePolled'
import { formatDateTime, formatNumber, type Lang } from '@/format'
import { todayIn } from '@/format/localdate'
import { useSiteStore } from '@/stores/site'
import { barFill, summarize, type Level, type QualityNote } from './model'

/** `range`: the local days the page shows, today without it; `note`: its own details. */
const props = defineProps<{ range?: { from: string; to: string }; note?: QualityNote }>()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const site = useSiteStore()
const refreshMs = 60_000
const listed = 4

const range = computed(() => {
  if (!site.model) return null
  const today = todayIn(site.model.tz)
  return props.range ?? { from: today, to: today }
})
const quality = usePolled(range, fetchQuality, refreshMs)
const q = computed(() => (quality.data.value ? summarize(quality.data.value) : null))

const dialog = ref<HTMLDialogElement | null>(null)
const open = ref(false)
// Devices are loaded only while the popover is open.
const devices = usePolled(
  () => (open.value ? (true as const) : null),
  fetchDevices,
  refreshMs,
)
function show(): void {
  open.value = true
  dialog.value?.showModal()
}
function close(): void {
  dialog.value?.close()
  open.value = false
}
function refresh(): void {
  void quality.reload()
  void devices.reload()
}

const colors: Record<Level, string> = {
  excellent: 'var(--better)',
  good: 'var(--battery)',
  patchy: 'var(--notice)',
  poor: 'var(--fault)',
}
const color = computed(() => (q.value?.level ? colors[q.value.level] : 'var(--ink-2)'))
const levelText = (l: Level) =>
  ({
    excellent: t('health.level.excellent'),
    good: t('health.level.good'),
    patchy: t('health.level.patchy'),
    poor: t('health.level.poor'),
  })[l]
const word = computed(() => (q.value?.level ? levelText(q.value.level) : t('health.level.none')))
const percent = computed(() =>
  q.value?.percent === null || !q.value ? '–' : `${formatNumber(q.value.percent, lang.value, 0)} %`,
)
const label = computed(() => `${t('health.title')}: ${percent.value}, ${word.value}`)

function seriesName(s: QualitySeries): string {
  const name = site.model?.meters.find((m) => m.id === s.meter)?.label ?? s.meter
  const way = s.channel === 'energy_in' ? t('health.in') : t('health.out')
  return `${name} · ${way}`
}
const slots = (n: number) => t('health.slots', { n: formatNumber(n, lang.value, 0) }, n)

interface Row {
  id: string
  name: string
  value: string
  color: string
}
interface Section {
  title: string
  sum: string
  rows: Row[]
}
const ok = 'var(--battery)'
/** The worst series by name, the rest as one row. */
function seriesRows(list: QualitySeries[], key: 'missing' | 'estimated', c: string): Row[] {
  const rows = list.slice(0, listed).map((s) => ({
    id: `${s.meter}/${s.channel}`,
    name: seriesName(s),
    value: slots(s[key]),
    color: c,
  }))
  const rest = list.length - rows.length
  if (rest > 0) rows.push({ id: 'rest', name: t('health.more', { n: rest }), value: '', color: c })
  return rows
}
const seriesSection = computed<Section | null>(() => {
  const v = q.value
  if (!v) return null
  const complete = v.series - v.gaps.length
  const rows = seriesRows(v.gaps, 'missing', 'var(--fault)')
  if (complete > 0) {
    rows.push({ id: 'ok', name: t('health.complete', { n: complete }, complete), value: '', color: ok })
  }
  return { title: t('health.series'), sum: `${complete} / ${v.series}`, rows }
})
const stateText = (d: DeviceInfo) => {
  const at = d.last_poll && site.model
    ? formatDateTime(d.last_poll.at, lang.value, site.model.tz, { timeStyle: 'medium' })
    : ''
  if (d.state === 'online') return at
  const state = {
    offline: t('devices.state.offline'),
    stale: t('devices.state.stale'),
    unconfigured: t('devices.state.unconfigured'),
  }[d.state]
  return at ? `${state} · ${at}` : state
}
const deviceColor = { online: ok, stale: 'var(--notice)', offline: 'var(--fault)', unconfigured: 'var(--ink-2)' }
const deviceSection = computed<Section>(() => {
  const list = devices.data.value?.devices ?? []
  return {
    title: t('health.devices'),
    sum: t('health.online', { online: site.devicesOnline, total: site.devicesTotal }),
    rows: list.map((d) => ({ id: d.id, name: d.id, value: stateText(d), color: deviceColor[d.state] })),
  }
})
const estimateSection = computed<Section | null>(() => {
  const v = q.value
  if (!v) return null
  const rows = seriesRows(v.estimates, 'estimated', 'var(--notice)')
  if (!rows.length) rows.push({ id: 'none', name: t('health.noEstimate'), value: '', color: ok })
  return { title: t('health.estimated'), sum: String(v.estimates.length), rows }
})
/** Server time of the newest poll: when the data last changed. */
const updated = computed(() => {
  const polls = devices.data.value?.devices.map((d) => d.last_poll?.at ?? '') ?? []
  return polls.sort().at(-1) ?? ''
})
const updateSection = computed<Section>(() => {
  const at = (options: Intl.DateTimeFormatOptions) =>
    site.model && updated.value
      ? formatDateTime(updated.value, lang.value, site.model.tz, options)
      : '–'
  return {
    title: t('health.update'),
    sum: '',
    rows: [
      { id: 'date', name: t('health.date'), value: at({ dateStyle: 'full' }), color: ok },
      { id: 'time', name: t('health.time'), value: at({ timeStyle: 'medium' }), color: ok },
    ],
  }
})
const noteSection = computed<Section | null>(() => {
  const n = props.note
  if (!n) return null
  const rows = n.rows.map((r) => ({ id: r.name, ...r, color: 'var(--ink-2)' }))
  return { title: n.title, sum: '', rows }
})
const sections = computed(() =>
  [
    noteSection.value,
    seriesSection.value,
    deviceSection.value,
    estimateSection.value,
    updateSection.value,
  ].filter((s): s is Section => s !== null),
)
</script>

<template>
  <div v-if="site.model">
    <button
      type="button"
      class="flex min-h-11 items-center gap-2 rounded-control border border-line bg-tile px-3 hover:bg-well"
      aria-haspopup="dialog"
      :aria-expanded="open"
      :aria-label="label"
      :title="label"
      @click="show"
    >
      <span class="flex h-4.5 items-end gap-0.5" aria-hidden="true">
        <span
          v-for="(fill, i) in barFill(q?.percent ?? null)"
          :key="i"
          class="w-1.25 rounded-xs"
          :style="{
            height: `${6 + i * 3}px`,
            background: `linear-gradient(to top, ${color} ${fill}%, var(--line) ${fill}%)`,
          }"
        />
      </span>
      <span class="text-sm font-semibold tabular-nums">{{ percent }}</span>
    </button>
    <dialog
      ref="dialog"
      class="health glass-solid rounded-card p-0 text-ink"
      :aria-label="t('health.title')"
      @click.self="close"
      @close="open = false"
    >
      <div v-if="open" class="flex flex-col gap-3 p-4">
        <div class="flex items-center justify-between">
          <h2 class="text-lg font-semibold">{{ t('health.title') }}</h2>
          <button
            type="button"
            class="-my-2 -mr-2 grid size-11 place-items-center rounded-control text-ink-2 hover:bg-well"
            :aria-label="t('common.close')"
            @click="close"
          >
            <X :size="20" aria-hidden="true" />
          </button>
        </div>
        <p v-if="quality.error.value" class="text-sm" style="color: var(--fault)">
          {{ t(quality.error.value) }}
        </p>
        <div v-if="q">
          <div class="flex items-baseline gap-2">
            <span class="text-2xl font-bold tabular-nums">{{ percent }}</span>
            <span class="font-semibold">{{ word }}</span>
          </div>
          <div class="mt-1.5 flex h-3 overflow-hidden rounded-full bg-line" aria-hidden="true">
            <span :style="{ width: `${q.measured}%`, background: color }" />
            <span class="opacity-35" :style="{ width: `${q.estimated}%`, background: color }" />
          </div>
          <p class="mt-1 text-xs text-ink-2">
            {{ t('health.split', { measured: q.measured, estimated: q.estimated, missing: q.missing }) }}
          </p>
        </div>
        <section v-for="s in sections" :key="s.title">
          <div class="flex items-baseline justify-between pb-1">
            <h3 class="font-semibold">{{ s.title }}</h3>
            <span class="text-xs text-ink-2">{{ s.sum }}</span>
          </div>
          <ul>
            <li
              v-for="r in s.rows"
              :key="r.id"
              class="flex min-h-9 items-center gap-2.5 border-t border-line text-sm"
            >
              <span class="size-2 shrink-0 rounded-full" :style="{ background: r.color }" />
              <span class="min-w-0 flex-1 py-1">{{ r.name }}</span>
              <span class="text-right tabular-nums">{{ r.value }}</span>
            </li>
          </ul>
        </section>
        <button
          type="button"
          class="flex min-h-11 items-center justify-center gap-2 rounded-control border border-line bg-tile text-sm hover:bg-well"
          @click="refresh"
        >
          <RefreshCw :size="16" aria-hidden="true" />{{ t('health.refresh') }}
        </button>
      </div>
    </dialog>
  </div>
</template>

<style scoped>
/* Below the header, at the right edge, where its button is. */
.health {
  width: min(22.5rem, calc(100vw - 1.5rem));
  max-height: calc(100dvh - 6rem - var(--safe-top) - var(--safe-bottom));
  margin: calc(4rem + var(--safe-top)) max(0.75rem, var(--safe-right)) auto auto;
}
.health::backdrop {
  background: rgb(0 0 0 / 0.28);
}
</style>
