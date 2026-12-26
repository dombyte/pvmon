<script setup lang="ts">
import SheetDone from '@/components/SheetDone.vue'
import { useLayout } from '@/layout/mode'
// The data quality of the page, top right (spec 11.6): five rising bars that fill with the
// share of the expected 15-minute values, and a popover with the details.
import { RefreshCw, X } from '@lucide/vue'
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { fetchDevices, fetchQuality } from '@/api/client'
import type { DeviceInfo } from '@/api/types'
import { usePolled } from '@/composables/usePolled'
import { formatDateTime, formatDuration, formatNumber, type Lang } from '@/format'
import { useToday } from '@/composables/useToday'
import { todayIn } from '@/format/localdate'
import { useSiteStore } from '@/stores/site'
import {
  barFill,
  slotSpan,
  summarize,
  type Level,
  type MeterQuality,
  type QualityNote,
} from './model'

/** `range`: the local days the page shows, today without it; `note`: its own details. */
const props = defineProps<{ range?: { from: string; to: string }; note?: QualityNote }>()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const site = useSiteStore()
const refreshMs = 60_000

const today = useToday(() => site.model?.tz)
const range = computed(() => {
  if (!today.value) return null
  return props.range ?? { from: today.value, to: today.value }
})
// A finished range does not change any more.
const quality = usePolled(range, fetchQuality, refreshMs, () => !!range.value && range.value.to >= today.value)
const q = computed(() => (quality.data.value ? summarize(quality.data.value) : null))

const { phone } = useLayout()
const dialog = ref<HTMLDialogElement | null>(null)
const open = ref(false)
// Devices are loaded only while the popover is open.
const devices = usePolled(
  () => (open.value ? (true as const) : null),
  fetchDevices,
  refreshMs,
)
/** Wide windows open the popover under its button, wherever the centred page puts it. */
const trigger = ref<HTMLButtonElement | null>(null)
const anchor = ref<Record<string, string>>({})
function place(): void {
  const r = trigger.value?.getBoundingClientRect()
  if (!r) return
  const right = document.documentElement.clientWidth - r.right
  anchor.value = { '--top': `${r.bottom + 6}px`, '--right': `${right}px` }
}
function show(): void {
  place()
  window.addEventListener('resize', place)
  open.value = true
  dialog.value?.showModal()
}
function close(): void {
  dialog.value?.close()
  closed()
}
/** Also after Escape, which closes the dialog itself. */
function closed(): void {
  window.removeEventListener('resize', place)
  open.value = false
}
onBeforeUnmount(closed)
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

/** "1 h 15 min" or "2.5 days" for a number of 15-minute slots. */
function duration(slots: number): string {
  const span = slotSpan(slots)
  return 'ms' in span
    ? formatDuration(span.ms, lang.value)
    : t('health.days', { n: formatNumber(span.days, lang.value, 1, 0) })
}

interface Row {
  id: string
  name: string
  value: string
  color: string
}
interface Section {
  title: string
  sum?: string
  rows: Row[]
}
const ok = 'var(--battery)'
/** "complete", or how long the meter's data is missing or estimated. */
function meterRow(m: MeterQuality): Row {
  const parts: string[] = []
  if (m.missing) parts.push(t('health.isMissing', { time: duration(m.missing) }))
  if (m.estimated) parts.push(t('health.isEstimated', { time: duration(m.estimated) }))
  const worst = m.missing ? 'var(--fault)' : m.estimated ? 'var(--notice)' : ok
  return {
    id: m.meter,
    name: site.model?.meters.find((x) => x.id === m.meter)?.label ?? m.meter,
    value: parts.join(' · ') || t('health.full'),
    color: worst,
  }
}
const dataSection = computed<Section | null>(() =>
  q.value?.slots ? { title: t('health.data'), rows: q.value.meters.map(meterRow) } : null,
)
const stateText = (d: DeviceInfo) => {
  // The date too when the last answer is not from today.
  const old = d.last_poll && site.model && todayIn(site.model.tz, new Date(d.last_poll.at))
  const at = d.last_poll && site.model
    ? formatDateTime(d.last_poll.at, lang.value, site.model.tz, {
        timeStyle: 'medium',
        ...(old !== today.value && { dateStyle: 'medium' }),
      })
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
/** Server time of the newest poll: when the data last changed. */
const updated = computed(() => {
  const polls = devices.data.value?.devices.map((d) => d.last_poll?.at ?? '') ?? []
  return polls.sort().at(-1) ?? ''
})
const updateSection = computed<Section>(() => {
  const at =
    site.model && updated.value
      ? formatDateTime(updated.value, lang.value, site.model.tz, {
          dateStyle: 'medium',
          timeStyle: 'medium',
        })
      : '–'
  return {
    title: t('health.update'),
    rows: [{ id: 'at', name: t('health.latest'), value: at, color: ok }],
  }
})
const noteSection = computed<Section | null>(() => {
  const n = props.note
  if (!n) return null
  const rows = n.rows.map((r) => ({ id: r.name, ...r, color: 'var(--ink-2)' }))
  return { title: n.title, rows }
})
const sections = computed(() =>
  [dataSection.value, noteSection.value, deviceSection.value, updateSection.value].filter(
    (s): s is Section => s !== null,
  ),
)
</script>

<template>
  <div v-if="site.model">
    <button
      ref="trigger"
      type="button"
      class="flex min-h-11 items-center gap-2 rounded-full px-2 hover:bg-fill"
      aria-haspopup="dialog"
      :aria-expanded="open"
      :aria-label="label"
      :title="label"
      @click="show"
    >
      <span class="flex h-4.5 items-end gap-0.5" aria-hidden="true">
        <!-- A fill element, not a hard-stop gradient: Safari blurs gradient stops. -->
        <span
          v-for="(fill, i) in barFill(q?.percent ?? null)"
          :key="i"
          class="relative w-1.25 overflow-hidden rounded-xs bg-line"
          :style="{ height: `${6 + i * 3}px` }"
        >
          <span
            class="absolute inset-x-0 bottom-0"
            :style="{ height: `${fill}%`, background: color }"
          />
        </span>
      </span>
      <span class="text-sm font-semibold whitespace-nowrap tabular-nums">{{ percent }}</span>
    </button>
    <dialog
      ref="dialog"
      class="glass-solid p-0 text-ink"
      :class="phone ? 'bottom-sheet' : 'health rounded-card'"
      :style="phone ? undefined : anchor"
      :aria-label="t('health.title')"
      @click.self="close"
      @close="closed"
    >
      <div v-if="open" class="flex flex-col gap-3 p-4">
        <div class="sticky top-0 z-10 -m-4 mb-0 flex items-center justify-between bg-card-solid p-4 pb-1">
          <h2 class="text-lg font-semibold">{{ t('health.title') }}</h2>
          <button
            v-if="!phone"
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
          <p class="text-xs text-ink-2">
            {{ props.range ? t('health.scopeRange') : t('health.scopeToday') }}
          </p>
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
              class="flex min-h-9 items-center gap-2.5 border-t border-line py-1 text-sm"
            >
              <span class="size-2 shrink-0 rounded-full" :style="{ background: r.color }" />
              <!-- A value too long to stand beside its name takes a line of its own. -->
              <span class="flex min-w-0 flex-1 flex-wrap justify-between gap-x-3 wrap-anywhere">
                <span>{{ r.name }}</span>
                <span class="ml-auto text-right tabular-nums">{{ r.value }}</span>
              </span>
            </li>
          </ul>
        </section>
        <p v-if="q?.estimated" class="text-xs text-ink-2">{{ t('health.estimatedHelp') }}</p>
        <button
          type="button"
          class="flex min-h-11 items-center justify-center gap-2 rounded-full bg-fill text-sm hover:bg-well"
          @click="refresh"
        >
          <RefreshCw :size="16" aria-hidden="true" />{{ t('health.refresh') }}
        </button>
        <SheetDone v-if="phone" @click="close" />
      </div>
    </dialog>
  </div>
</template>

<style scoped>
/* Under its button: --top and --right come from the button's box. */
.health {
  width: min(22.5rem, calc(100vw - 1.5rem));
  max-height: calc(100dvh - var(--top) - 1rem - var(--safe-bottom));
  margin: var(--top) var(--right) auto auto;
}
.health::backdrop {
  background: rgb(0 0 0 / 0.28);
}
</style>
