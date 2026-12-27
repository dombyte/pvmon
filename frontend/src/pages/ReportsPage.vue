<script setup lang="ts">
import { addDays } from '@/format/localdate'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarDays, Check, ChevronDown, Download } from '@lucide/vue'
import { useLayout } from '@/layout/mode'
import { useSiteStore } from '@/stores/site'
import Page from '@/components/Page.vue'
import SelectField from '@/components/select/SelectField.vue'
import DateRangeField from '@/components/date/DateRangeField.vue'
import type { QualityNote } from '@/health/model'
import { formatDayList, formatLocalDate, type Lang } from '@/format'
import {
  compares,
  hasFinishedDay,
  presetOf,
  presetRange,
  presets,
  type Compare,
  type Preset,
} from '@/reports/period'
import ReportBody from '@/reports/ReportBody.vue'
import SheetOrInline from '@/reports/SheetOrInline.vue'
import { useReport } from '@/reports/useReport'

const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const site = useSiteStore()
const { today, query, report, error, update, download, downloading, downloadError } = useReport(
  () => locale.value,
)
const active = computed(() =>
  query.value && today.value ? presetOf(query.value.from, query.value.to, today.value) : null,
)
const presetLabel = (p: Preset) => {
  switch (p) {
    case 'last_month':
      return t('reports.preset.lastMonth')
    case 'this_month':
      return t('reports.preset.thisMonth')
    case 'last_year':
      return t('reports.preset.lastYear')
    case 'this_year':
      return t('reports.preset.thisYear')
    default:
      return t('reports.preset.last30')
  }
}
const compareLabel = (c: Compare) =>
  c === 'previous'
    ? t('reports.compare.previous')
    : c === 'none'
      ? t('reports.compare.none')
      : t('reports.compare.lastYear')
const unavailable = (p: Preset) =>
  !!today.value && !hasFinishedDay(presetRange(p, today.value).from, today.value)
const presetOptions = computed(() => [
  // A range of its own has no preset; the entry only names it.
  ...(active.value ? [] : [{ value: 'custom' as const, label: t('history.custom') }]),
  ...presets.filter((p) => !unavailable(p)).map((p) => ({ value: p, label: presetLabel(p) })),
])
const preset = computed<Preset | 'custom'>({
  get: () => active.value ?? 'custom',
  set: (p) => {
    if (p !== 'custom') update(presetRange(p, today.value))
  },
})
/** Today alone has no finished day: it starts yesterday. */
const pick = (from: string, to: string) =>
  update({ from: from === today.value ? addDays(from, -1) : from, to })
const { phone } = useLayout()
const periodSheet = ref<InstanceType<typeof SheetOrInline> | null>(null)
const exportSheet = ref<InstanceType<typeof SheetOrInline> | null>(null)
const day = (d: string) => formatLocalDate(d, lang.value)
const compareRange = computed(() => {
  const c = report.value?.comparison
  return c ? `${day(c.from)} – ${day(c.to)}` : ''
})
const compareOptions = computed(() => compares.map((c) => ({ value: c, label: compareLabel(c) })))
const compare = computed<Compare>({
  get: () => query.value?.compare ?? 'last_year',
  set: (c) => update({ compare: c }),
})
/** Why the whole report is empty: nothing stored yet, or all of it is later. */
const noData = computed(() => {
  const since = site.model?.data_since
  const total = report.value?.summary.total
  // data_since is from the last load of the site: figures in the report win.
  if (!total || total.pv_kwh != null || total.consumption_kwh != null) return null
  if (!query.value || since === undefined) return null
  if (since === null) return t('reports.noData')
  return query.value.to < since ? t('reports.beforeData', { date: day(since) }) : null
})
const maxDays = 12
/** The days and meters the report misses or estimates, for the data quality popover. */
const note = computed<QualityNote | undefined>(() => {
  const r = report.value
  if (!r) return undefined
  const { complete_days, days, fallback_days } = r.summary
  const rows = [{ name: t('reports.daysWithData'), value: `${complete_days} / ${days}` }]
  if (r.missing_days.length) {
    const value = formatDayList(r.missing_days, lang.value, maxDays)
    rows.push({ name: t('reports.missing'), value })
  }
  if (fallback_days)
    rows.push({ name: t('reports.fallbackShort'), value: String(fallback_days) })
  return { title: t('reports.quality'), rows }
})
</script>

<template>
  <Page
    :title="t('nav.reports')"
    :range="query ? { from: query.from, to: query.to } : undefined"
    :note="note"
  >
    <!-- One bar on wide screens; phones have a period and an export button. -->
    <div v-if="query" class="flex flex-wrap items-center gap-2">
      <button
        v-if="phone"
        type="button"
        class="flex min-h-11 flex-1 items-center justify-center gap-1.5 rounded-full bg-fill px-1.5 text-sm font-semibold whitespace-nowrap tabular-nums"
        aria-haspopup="dialog"
        @click="periodSheet?.show()"
      >
        <CalendarDays :size="18" aria-hidden="true" />
        {{ active ? presetLabel(active) : `${day(query.from)} – ${day(query.to)}` }}
        <ChevronDown :size="16" class="text-ink-2" aria-hidden="true" />
      </button>
      <SheetOrInline ref="periodSheet" :sheet="phone" :label="t('reports.period')">
        <SelectField
          v-if="!phone"
          v-model="preset"
          :options="presetOptions"
          :label="t('reports.presetLabel')"
        />
        <ul v-else>
          <li v-for="o in presetOptions" :key="o.value" class="border-t border-line first:border-t-0">
            <button
              type="button"
              class="flex min-h-11 w-full items-center justify-between gap-2 text-left"
              :aria-pressed="o.value === preset"
              @click="preset = o.value"
            >
              {{ o.label }}
              <Check v-if="o.value === preset" :size="18" class="text-accent" aria-hidden="true" />
            </button>
          </li>
        </ul>
        <DateRangeField
          :from="query.from"
          :to="query.to"
          :label="t('reports.period')"
          :max="today"
          :today="today"
          @pick="pick"
        />
        <div
          class="flex flex-wrap items-center gap-2 rounded-full border border-dashed border-ink-2/50 py-0.5 pr-1 pl-3 text-sm text-ink-2"
        >
          <span aria-hidden="true">{{ t('reports.comparedTo') }}</span>
          <SelectField v-model="compare" :options="compareOptions" :label="t('reports.compareLabel')" />
          <span v-if="compareRange" class="pr-2 tabular-nums">{{ compareRange }}</span>
        </div>
        <p v-if="presets.some(unavailable)" class="text-sm text-ink-2">
          {{ t('reports.noFinishedDay') }}
        </p>
      </SheetOrInline>
      <button
        v-if="phone"
        type="button"
        class="flex min-h-11 items-center gap-1.5 rounded-full bg-accent px-4 text-sm font-semibold text-on-accent"
        aria-haspopup="dialog"
        @click="exportSheet?.show()"
      >
        <Download :size="16" aria-hidden="true" />
        <!-- The narrowest phones show the icon; the name stays for screen readers. -->
        <span class="max-[399px]:sr-only">{{ t('reports.export') }}</span>
      </button>
      <SheetOrInline ref="exportSheet" :sheet="phone" :label="t('reports.export')">
        <div class="flex gap-2" :class="phone ? '' : 'ml-auto'">
          <button
            v-for="f in ['pdf', 'csv'] as const"
            :key="f"
            type="button"
            class="flex min-h-11 flex-1 items-center justify-center gap-1.5 rounded-full bg-fill px-4 text-sm font-semibold disabled:opacity-60"
            :disabled="downloading !== null || !report"
            @click="download(f)"
          >
            <Download :size="16" aria-hidden="true" />
            {{ f === 'pdf' ? t('reports.pdf') : t('reports.csv') }}
          </button>
        </div>
        <p v-if="downloadError" class="text-sm" style="color: var(--fault)" role="alert">
          {{ t(downloadError) }}
        </p>
      </SheetOrInline>
      <!-- The sheet hides the dates: phones keep them on the page. -->
      <p v-if="phone" class="w-full px-1 text-xs text-ink-2 tabular-nums">
        {{ day(query.from) }} – {{ day(query.to) }}
        <template v-if="compare !== 'none'">
          · {{ t('reports.comparedTo') }} {{ compareLabel(compare) }}
        </template>
      </p>
    </div>
    <p v-if="error" class="text-sm" style="color: var(--fault)" role="alert">
      {{ t(error) }}
    </p>
    <template v-if="report">
      <p v-if="noData" class="rounded-control bg-tile p-3 text-sm" role="status">{{ noData }}</p>
      <p v-if="report.today_excluded" class="text-sm text-ink-2">
        {{ t('reports.todayExcluded') }}
      </p>
      <ReportBody :report="report" />
    </template>
  </Page>
</template>
