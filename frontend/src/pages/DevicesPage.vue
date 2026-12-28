<script setup lang="ts">
// Devices (spec 11.3): one card per device with its state, live power per meter and its
// level per day; devices that need a look come first.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { ChevronRight, TriangleAlert } from '@lucide/vue'
import { fetchDevices, fetchStatusOverview } from '@/api/client'
import type { DeviceInfo } from '@/api/types'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import { deviceLine } from '@/devices/line'
import StateLine from '@/devices/StateLine.vue'
import StatusBars from '@/devices/StatusBars.vue'
import StatusLegend from '@/devices/StatusLegend.vue'
import { dayLevels, daySpans, newest, type DaySpan } from '@/devices/status'
import { statusChoices as choices, useStatusDays } from '@/devices/useStatusDays'
import { formatNumber, formatPower, type Lang } from '@/format'
import { useSubscription } from '@/live/useSubscription'
import { directed } from '@/overview/power'
import { useDirectionText } from '@/overview/useNodeLabel'
import { useSiteStore } from '@/stores/site'

const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const site = useSiteStore()
const direction = useDirectionText()
const { stored, n, today, days, desktop } = useStatusDays()

/** Device states change with the health sweep; the day levels change slowly. */
const refreshMs = 15_000
const statusRefreshMs = 60_000
const { data, error } = usePolled(true, fetchDevices, refreshMs)
const status = usePolled(
  () => (days.value[0] ? { start: days.value[0], end: today.value } : null),
  fetchStatusOverview,
  statusRefreshMs,
)

const powerMeters = (d: DeviceInfo) =>
  (site.model?.meters ?? []).filter(
    (m) => m.device === d.id && m.series.includes(`${m.id}/power`),
  )
const keys = computed(() =>
  (data.value?.devices ?? []).flatMap((d) => powerMeters(d).map((m) => `${m.id}/power`)),
)
const { values, connected } = useSubscription(keys)
function meters(d: DeviceInfo) {
  return powerMeters(d).map((m) => {
    const raw = values.value[`${m.id}/power`]?.value
    const w = d.state !== 'offline' && typeof raw === 'number' ? raw : undefined
    const kind = m.role === 'grid' || m.role === 'battery' ? m.role : 'pv'
    const power = formatPower(directed(kind, w).power, lang.value)
    return { id: m.id, label: m.label, text: `${direction(kind, w)} ${power}`.trim() }
  })
}

const rows = computed(() => {
  const all = (data.value?.devices ?? []).map((d) => {
    const changes = status.data.value?.devices.find((s) => s.id === d.id)?.changes ?? []
    const last = newest(changes)
    const spans = site.model
      ? daySpans(
          changes.map((c) => ({ ...c, key: c.level })),
          days.value,
          site.model.tz,
          Date.now(),
        )
      : undefined
    const line = deviceLine(d.state, last)
    return { d, last, line, spans, levels: dayLevels(changes, days.value) }
  })
  return all.sort((a, b) => b.line.rank - a.line.rank || a.d.id.localeCompare(b.d.id))
})
const summary = computed(() => {
  const count = (f: (r: (typeof rows.value)[number]) => boolean) => rows.value.filter(f).length
  const offline = count((r) => r.d.state === 'offline')
  const faults = count((r) => r.line.level === 'fault')
  const warnings = count((r) => r.line.level === 'notice' || r.d.state === 'stale')
  return [
    t('devices.count', { n: rows.value.length }),
    ...(offline ? [t('devices.countOffline', { n: offline })] : []),
    ...(faults ? [t('devices.countFaults', { n: faults })] : []),
    ...(warnings ? [t('devices.countWarnings', { n: warnings })] : []),
  ].join(' · ')
})
const levelName = (s: DaySpan) => t(`status.level.${s.level}`)
const dayLink = (id: string) => (day: string) => ({
  name: 'device',
  params: { id },
  query: { day },
  hash: '#status',
})
</script>

<template>
  <Page :title="t('nav.devices')">
    <p v-if="error || status.error.value" class="text-sm text-fault" role="alert">
      {{ t(error ?? status.error.value ?? '') }}
    </p>
    <p v-if="data && !rows.length" class="text-sm text-ink-2">{{ t('sidebar.noDevices') }}</p>
    <template v-if="rows.length">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <p class="font-semibold">{{ summary }}</p>
        <div v-if="desktop" class="seg flex" role="group" :aria-label="t('status.range')">
          <button
            v-for="c in choices"
            :key="c"
            type="button"
            class="min-h-10 px-4 text-sm"
            :class="stored === c ? 'toggle-on' : 'text-ink-2'"
            :aria-pressed="stored === c"
            @click="stored = c"
          >
            {{ t('status.days', { n: c }) }}
          </button>
        </div>
      </div>
      <StatusLegend />
      <p v-if="!connected && Object.keys(values).length" class="text-sm text-ink-2" role="status">
        {{ t('devices.disconnected') }}
      </p>
      <Card v-for="r in rows" :key="r.d.id">
        <RouterLink
          :to="{ name: 'device', params: { id: r.d.id } }"
          class="press-flat -m-2 mb-1 flex flex-col gap-2 rounded-control p-2 hover:bg-well"
        >
          <span class="flex items-center justify-between gap-3">
            <span class="min-w-0">
              <h2 class="inline text-lg font-semibold">{{ r.d.id }}</h2>
              <span class="ml-2 text-sm break-words text-ink-2">
                {{ r.d.vendor }} · {{ r.d.models[0] ?? r.d.profile }}
              </span>
            </span>
            <ChevronRight :size="18" class="shrink-0 text-ink-2" aria-hidden="true" />
          </span>
          <span class="flex flex-wrap items-center gap-x-3">
            <StateLine :state="r.d.state" :last="r.last" />
            <span v-if="r.d.last_poll && !r.d.last_poll.ok" class="text-sm text-ink-2">
              {{ t('devices.lastPollFailed', { ms: formatNumber(r.d.last_poll.took_ms, lang, 0) }) }}
            </span>
          </span>
          <span
            v-if="!r.d.verified"
            class="flex items-center gap-1.5 text-sm"
            style="color: var(--notice)"
          >
            <TriangleAlert :size="16" class="shrink-0" aria-hidden="true" />
            {{ t('devices.unverified') }}
          </span>
          <span class="flex flex-wrap gap-x-8 gap-y-2">
            <span v-for="m in meters(r.d)" :key="m.id">
              <span class="block text-xs text-ink-2">{{ m.label }}</span>
              <span class="font-semibold tabular-nums" :class="connected ? '' : 'text-ink-2'">
                {{ m.text }}
              </span>
            </span>
          </span>
        </RouterLink>
        <StatusBars
          :levels="r.levels"
          :spans="r.spans"
          :span-label="levelName"
          :days="days"
          :label="t('status.history', { name: r.d.id })"
          :link="dayLink(r.d.id)"
        />
      </Card>
      <p class="text-xs text-ink-2">{{ t('status.subtitle', { n }) }}</p>
    </template>
  </Page>
</template>
