<script setup lang="ts">
// Settings area "System log" (spec 11.3): the lines this instance keeps in memory, in a window
// that scrolls by itself. It follows new lines while the reader is at the end and stands still
// after a scroll up or an opened line.
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, Download, Pause, WifiOff } from '@lucide/vue'
import Card from '@/components/Card.vue'
import SelectField from '@/components/select/SelectField.vue'
import { saveBlob } from '@/composables/saveBlob'
import { formatDateTime, type Lang } from '@/format'
import { todayIn } from '@/format/localdate'
import { useSiteStore } from '@/stores/site'
import type { LogEntry } from '@/api/types'
import {
  filterLogs,
  levelFilters,
  otherFields,
  valuesOf,
  type LevelFilter,
  type LogFilter,
} from './logs'
import { useLogTail } from './useLogTail'

const { t, locale } = useI18n()
const site = useSiteStore()
const { lines, error, loaded, pausedAt, number, gaps, pause, follow, load } = useLogTail()

const filter = ref<LogFilter>({ level: 'all', component: '', device: '', text: '' })
const found = computed(() => filterLogs(lines.value, filter.value))
/** What the view stands on: everything, or the lines up to the pause. */
const view = computed(() => {
  const last = pausedAt.value
  return last === null ? found.value : found.value.filter((e) => number(e) <= last)
})
const fresh = computed(() => found.value.length - view.value.length)
// A phone cannot take thousands of rows: the newest, older ones on demand.
const step = 500
const limit = ref(step)
const rows = computed(() => view.value.slice(-limit.value))

const wrap = ref(false)
const open = ref(new Set<number>())
const box = ref<HTMLElement | null>(null)
const toEnd = () => {
  if (box.value) box.value.scrollTop = box.value.scrollHeight
}
// Wrapping makes rows taller: the end moves like with a new line.
watch(
  [rows, wrap],
  () => {
    if (pausedAt.value === null) void nextTick(toEnd)
  },
  { immediate: true },
)
function resume(): void {
  follow()
  limit.value = step
  open.value = new Set()
  void nextTick(toEnd)
}
function scrolled(): void {
  const v = box.value
  if (!v) return
  const atEnd = v.scrollHeight - v.scrollTop - v.clientHeight < 24
  // The fields of an opened last line are below it: reading them does not resume.
  if (atEnd && pausedAt.value !== null && !open.value.size) resume()
  else if (!atEnd) pause()
}
watch(filter, resume, { deep: true })
async function older(): Promise<void> {
  pause()
  const v = box.value
  const before = v?.scrollHeight ?? 0
  limit.value += step
  await nextTick()
  // The line being read stays where it is.
  if (v) v.scrollTop += v.scrollHeight - before
}

function toggle(e: LogEntry): void {
  // A drag that selects text to copy is no tap.
  if (window.getSelection()?.toString()) return
  pause()
  const next = new Set(open.value)
  if (!next.delete(number(e))) next.add(number(e))
  open.value = next
}

// Keys spelled out for the i18n key check.
const levelLabel = computed<Record<LevelFilter, string>>(() => ({
  all: t('settings.syslog.all'),
  warn: t('settings.syslog.warn'),
  error: t('settings.syslog.error'),
}))
const options = (field: 'component' | 'device') => [
  { value: '', label: t('settings.syslog.any') },
  ...valuesOf(lines.value, field, filter.value[field]).map((v) => ({ value: v, label: v })),
]
const tz = computed(() => site.model?.tz ?? Intl.DateTimeFormat().resolvedOptions().timeZone)
const when = (at: string, style: Intl.DateTimeFormatOptions) =>
  formatDateTime(at, locale.value as Lang, tz.value, style)
const kind = (level: string) =>
  level === 'warn' ? 'warn' : ['error', 'fatal', 'panic'].includes(level) ? 'error' : ''
const fields = (e: LogEntry) => {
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
    <div class="flex flex-wrap items-center gap-2">
      <div class="seg flex flex-wrap" role="group" :aria-label="t('settings.syslog.level')">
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
        class="min-h-11 min-w-40 flex-1 rounded-control bg-fill px-4 text-sm"
        :placeholder="t('settings.syslog.search')"
        :aria-label="t('settings.syslog.search')"
      />
      <button
        type="button"
        class="flex min-h-11 items-center gap-2 rounded-control bg-fill px-4 text-sm font-semibold"
        :aria-pressed="!error && pausedAt === null"
        @click="error ? load() : pausedAt === null ? pause() : resume()"
      >
        <template v-if="error">
          <WifiOff :size="16" class="text-fault" aria-hidden="true" />
          {{ t('settings.syslog.lost', { time: loaded ? when(loaded.toISOString(), { timeStyle: 'medium' }) : '–' }) }}
        </template>
        <template v-else-if="pausedAt === null">
          <span class="size-2.5 rounded-full bg-battery" aria-hidden="true" />
          {{ t('settings.syslog.live') }}
        </template>
        <template v-else>
          <Pause :size="16" aria-hidden="true" />{{ t('settings.syslog.paused') }}
        </template>
      </button>
      <button
        type="button"
        class="min-h-11 rounded-control px-4 text-sm"
        :class="wrap ? 'toggle-on' : 'bg-fill'"
        :aria-pressed="wrap"
        @click="wrap = !wrap"
      >
        {{ t('settings.syslog.wrap') }}
      </button>
    </div>
    <p v-if="error" class="mt-2 text-sm text-fault" role="alert">{{ t(error) }}</p>
    <div class="relative -mx-4 mt-3 md:-mx-5">
      <div
        ref="box"
        class="h-[min(60vh,560px)] min-h-70 overflow-y-auto overscroll-contain [overflow-anchor:none] border-y border-line bg-well font-mono text-xs"
        role="log"
        aria-live="off"
        :aria-label="t('settings.syslog.title')"
        tabindex="0"
        @scroll.passive="scrolled"
      >
        <button
          v-if="view.length > rows.length"
          type="button"
          class="press-flat min-h-11 w-full text-ink-2"
          @click="older"
        >
          {{ t('settings.syslog.older') }}
        </button>
        <p v-if="loaded && !found.length" class="p-3 font-sans text-sm text-ink-2" role="status">
          {{ t('settings.syslog.none') }}
        </p>
        <!-- Each poll redraws the card: the rows only when they change. -->
        <div
          v-for="e in rows"
          :key="number(e)"
          v-memo="[open.has(number(e)), wrap, locale, tz, gaps.has(e)]"
        >
          <p v-if="gaps.has(e)" class="border-y border-line py-1 text-center text-ink-2">
            {{ t('settings.syslog.gap') }}
          </p>
          <button
            type="button"
            class="log-line press-flat"
            :class="[kind(e.level), { full: wrap || open.has(number(e)) }]"
            :aria-expanded="open.has(number(e))"
            @click="toggle(e)"
          >
            <span class="text-ink-2">{{ when(e.time, { dateStyle: 'short', timeStyle: 'medium' }) }}</span>
            <span class="level">{{ e.level }}</span>
            <span class="text-ink-2">{{ e.component }}</span>
            <span class="text-ink-2">{{ e.device }}</span>
            <span class="message">{{ open.has(number(e)) ? '▾' : '▸' }} {{ e.message }}</span>
          </button>
          <pre
            v-if="open.has(number(e)) && fields(e)"
            class="px-4 pb-2 break-words whitespace-pre-wrap text-ink-2 select-text"
          >{{ fields(e) }}</pre>
        </div>
      </div>
      <button
        v-if="pausedAt !== null"
        type="button"
        class="absolute right-3 bottom-3 flex min-h-10 items-center gap-1.5 rounded-control bg-accent px-4 text-sm font-semibold text-on-accent shadow-lg"
        @click="resume"
      >
        <ArrowDown :size="16" aria-hidden="true" />
        {{ fresh ? t('settings.syslog.fresh', { n: fresh }, fresh) : t('settings.syslog.resume') }}
      </button>
    </div>
    <div class="mt-3 flex flex-wrap items-center justify-between gap-2">
      <p class="text-sm text-ink-2">
        {{ t('settings.syslog.count', { shown: found.length, total: lines.length }) }}
      </p>
      <button
        type="button"
        class="flex min-h-11 items-center gap-2 rounded-control bg-fill px-4 text-sm font-semibold disabled:opacity-60"
        :disabled="!found.length"
        @click="download"
      >
        <Download :size="16" aria-hidden="true" />
        {{ t('settings.syslog.download', { n: found.length }) }}
      </button>
    </div>
  </Card>
</template>

<style scoped>
.log-line {
  display: grid;
  grid-template-columns: 9.5rem 3rem 5.5rem 5rem minmax(0, 1fr);
  gap: 0 0.5rem;
  width: 100%;
  padding: 0.125rem 1rem;
  text-align: left;
  border-left: 3px solid transparent;
}
.log-line:hover {
  background: var(--fill);
}
.log-line > span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.log-line.full > span {
  white-space: normal;
  overflow-wrap: anywhere;
}
.log-line.warn {
  border-left-color: var(--notice);
}
.log-line.warn > .level {
  color: var(--notice);
  font-weight: 700;
}
.log-line.error {
  border-left-color: var(--fault);
  background: color-mix(in srgb, var(--fault) 7%, transparent);
}
.log-line.error > .level {
  color: var(--fault);
  font-weight: 700;
}
/* The columns do not fit a phone: time, level and source in a row, the message below. */
@media (max-width: 767px) {
  .log-line {
    display: flex;
    flex-wrap: wrap;
    padding: 0.375rem 0.75rem;
  }
  .log-line > .message {
    flex-basis: 100%;
    white-space: normal;
  }
}
</style>
