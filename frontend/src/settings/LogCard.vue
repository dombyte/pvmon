<script setup lang="ts">
// Settings area "System log" (spec 11.3): the lines this instance keeps in memory. They load
// on opening and on "Refresh" only, so that rows do not move while someone reads.
import { computed, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download, RefreshCw } from '@lucide/vue'
import { errorKey, fetchLogs } from '@/api/client'
import type { LogEntry } from '@/api/types'
import Card from '@/components/Card.vue'
import SelectField from '@/components/select/SelectField.vue'
import { saveBlob } from '@/composables/saveBlob'
import { formatDateTime, type Lang } from '@/format'
import { todayIn } from '@/format/localdate'
import { useSiteStore } from '@/stores/site'
import {
  filterLogs,
  levelFilters,
  otherFields,
  valuesOf,
  type LevelFilter,
  type LogFilter,
} from './logs'

const { t, locale } = useI18n()
const site = useSiteStore()
// Not usePolled: it also reloads when the tab gets the focus back.
const data = shallowRef<LogEntry[] | null>(null)
const error = ref<string | null>(null)
const loading = ref(false)
const loadedAt = ref<Date | null>(null)
async function load(): Promise<void> {
  loading.value = true
  try {
    data.value = (await fetchLogs()).entries
    loadedAt.value = new Date()
    error.value = null
  } catch (err) {
    error.value = errorKey(err)
  } finally {
    loading.value = false
  }
}
void load()

const filter = ref<LogFilter>({ level: 'all', component: '', device: '', text: '' })
const entries = computed(() => data.value ?? [])
const found = computed(() => filterLogs(entries.value, filter.value))
const step = 200
const shown = ref(step)
watch(filter, () => (shown.value = step), { deep: true })

// Keys spelled out for the i18n key check.
const levelLabel = computed<Record<LevelFilter, string>>(() => ({
  all: t('settings.syslog.all'),
  warn: t('settings.syslog.warn'),
  error: t('settings.syslog.error'),
}))
const options = (field: 'component' | 'device') => [
  { value: '', label: t('settings.syslog.any') },
  ...valuesOf(entries.value, field).map((v) => ({ value: v, label: v })),
]
const tz = computed(() => site.model?.tz ?? Intl.DateTimeFormat().resolvedOptions().timeZone)
const when = (e: LogEntry) =>
  formatDateTime(e.time, locale.value as Lang, tz.value, {
    dateStyle: 'short',
    timeStyle: 'medium',
  })
const clock = (at: Date) =>
  formatDateTime(at.toISOString(), locale.value as Lang, tz.value, { timeStyle: 'medium' })
const color = (level: string) =>
  level === 'warn'
    ? 'var(--notice)'
    : ['error', 'fatal', 'panic'].includes(level)
      ? 'var(--fault)'
      : 'var(--ink-2)'
const details = (e: LogEntry) => {
  const rest = otherFields(e)
  return Object.keys(rest).length ? JSON.stringify(rest, null, 2) : ''
}
function download(): void {
  const json = JSON.stringify(found.value, null, 2)
  const name = `pvmon-log-${todayIn(tz.value, new Date())}.json`
  saveBlob(new Blob([json], { type: 'application/json' }), name)
}
</script>

<template>
  <Card :title="t('settings.syslog.title')">
    <div class="flex flex-col gap-3">
      <p class="text-sm text-ink-2">{{ t('settings.syslog.hint') }}</p>
      <div class="seg flex self-start" role="group" :aria-label="t('settings.syslog.level')">
        <button
          v-for="l in levelFilters"
          :key="l"
          type="button"
          class="min-h-10 px-3 text-sm"
          :class="filter.level === l ? 'toggle-on' : 'text-ink-2'"
          :aria-pressed="filter.level === l"
          @click="filter.level = l"
        >
          {{ levelLabel[l] }}
        </button>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <SelectField
          v-model="filter.component"
          :options="options('component')"
          :label="t('settings.syslog.component')"
          :prefix="`${t('settings.syslog.component')}:`"
        />
        <SelectField
          v-model="filter.device"
          :options="options('device')"
          :label="t('settings.syslog.device')"
          :prefix="`${t('settings.syslog.device')}:`"
        />
        <input
          v-model="filter.text"
          type="search"
          class="min-h-11 min-w-40 flex-1 rounded-full bg-fill px-4 text-sm"
          :placeholder="t('settings.syslog.search')"
          :aria-label="t('settings.syslog.search')"
        />
      </div>
      <div class="flex flex-wrap gap-2">
        <button
          type="button"
          class="flex min-h-11 items-center gap-2 rounded-full bg-fill px-4 text-sm font-semibold
            disabled:opacity-60"
          :disabled="loading"
          @click="load"
        >
          <RefreshCw :size="16" aria-hidden="true" />
          {{ loading ? t('common.loading') : t('settings.syslog.refresh') }}
        </button>
        <button
          type="button"
          class="flex min-h-11 items-center gap-2 rounded-full bg-fill px-4 text-sm font-semibold
            disabled:opacity-60"
          :disabled="!found.length"
          @click="download"
        >
          <Download :size="16" aria-hidden="true" />
          {{ t('settings.syslog.download', { n: found.length }) }}
        </button>
      </div>
      <p v-if="loadedAt" class="text-xs text-ink-2" role="status">
        {{ t('settings.syslog.asOf', { time: clock(loadedAt) }) }}
      </p>
      <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
      <p v-else-if="data && !found.length" class="text-sm text-ink-2" role="status">
        {{ t('settings.syslog.none') }}
      </p>
      <ul class="flex flex-col">
        <li
          v-for="(e, i) in found.slice(0, shown)"
          :key="found.length - i"
          class="border-t border-line py-2 text-sm first:border-t-0"
        >
          <div class="flex flex-wrap items-baseline gap-x-3 text-xs">
            <span class="text-ink-2 tabular-nums">{{ when(e) }}</span>
            <span class="font-semibold" :style="{ color: color(e.level) }">{{ e.level }}</span>
            <span class="text-ink-2">{{ e.component }} {{ e.device }}</span>
          </div>
          <p class="break-words">{{ e.message }}</p>
          <details v-if="details(e)" class="text-xs">
            <summary class="cursor-pointer text-ink-2">{{ t('settings.syslog.fields') }}</summary>
            <pre class="mt-1 overflow-x-auto rounded-chip bg-well p-2">{{ details(e) }}</pre>
          </details>
        </li>
      </ul>
      <button
        v-if="found.length > shown"
        type="button"
        class="min-h-11 self-start rounded-full px-3 text-sm text-ink-2 hover:bg-well"
        @click="shown += step"
      >
        {{ t('settings.syslog.more') }}
      </button>
    </div>
  </Card>
</template>
