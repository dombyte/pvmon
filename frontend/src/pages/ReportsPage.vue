<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download } from '@lucide/vue'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import SelectField from '@/components/select/SelectField.vue'
import DateRangeField from '@/components/date/DateRangeField.vue'
import type { QualityNote } from '@/health/model'
import { formatLocalDate, type Lang } from '@/format'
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
import { useReport } from '@/reports/useReport'

const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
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
const pick = (p: Preset) => update(presetRange(p, today.value))
const unavailable = (p: Preset) =>
  !!today.value && !hasFinishedDay(presetRange(p, today.value).from, today.value)
const compareOptions = computed(() => compares.map((c) => ({ value: c, label: compareLabel(c) })))
const compare = computed<Compare>({
  get: () => query.value?.compare ?? 'last_year',
  set: (c) => update({ compare: c }),
})
const period = computed(() =>
  report.value
    ? `${formatLocalDate(report.value.from, lang.value)} – ${formatLocalDate(report.value.to, lang.value)}`
    : '',
)
const maxDays = 12
/** The days and meters the report misses or estimates, for the data quality popover. */
const note = computed<QualityNote | undefined>(() => {
  const r = report.value
  if (!r) return undefined
  const { complete_days, days, fallback_days } = r.summary
  const rows = [{ name: t('reports.days', { n: complete_days, m: days }), value: '' }]
  if (r.missing_days.length) {
    const list = r.missing_days.slice(0, maxDays).map((d) => formatLocalDate(d, lang.value))
    rows.push({ name: `${t('reports.missing')} ${list.join(', ')}`, value: '' })
  }
  if (fallback_days)
    rows.push({ name: t('reports.fallback', { n: fallback_days }, fallback_days), value: '' })
  for (const q of r.quality)
    rows.push({
      name: q.label,
      value: t('reports.meterDays', { missing: q.missing_days, estimated: q.estimated_days }),
    })
  return { title: t('reports.quality'), rows }
})
</script>

<template>
  <Page
    :title="t('nav.reports')"
    :range="query ? { from: query.from, to: query.to } : undefined"
    :note="note"
  >
    <div class="grid grid-cols-1 items-start gap-3 min-[1024px]:grid-cols-[264px_minmax(0,1fr)]">
      <!-- The report settings: beside the report on wide screens, above it otherwise. -->
      <Card class="flex flex-col gap-4 min-[1024px]:sticky min-[1024px]:top-3">
        <div
          class="flex flex-wrap gap-1.5 min-[1024px]:flex-col"
          role="group"
          :aria-label="t('reports.period')"
        >
          <button
            v-for="p in presets"
            :key="p"
            type="button"
            class="min-h-10 rounded-control px-3 text-left text-sm disabled:opacity-60 max-[1023px]:border max-[1023px]:border-line"
            :class="active === p ? 'toggle-on' : 'text-ink-2 hover:bg-well'"
            :aria-pressed="active === p"
            :disabled="unavailable(p)"
            :aria-describedby="unavailable(p) ? 'no-finished-day' : undefined"
            @click="pick(p)"
          >
            {{ presetLabel(p) }}
          </button>
        </div>
        <p v-if="presets.some(unavailable)" id="no-finished-day" class="text-sm text-ink-2">
          {{ t('reports.noFinishedDay') }}
        </p>
        <template v-if="query">
          <div class="flex flex-col gap-1 text-sm">
            <span class="text-ink-2" aria-hidden="true">{{ t('reports.period') }}</span>
            <DateRangeField
              :from="query.from"
              :to="query.to"
              :label="t('reports.period')"
              :max="today"
              :today="today"
              @pick="(from, to) => update({ from, to })"
            />
          </div>
          <div class="flex flex-col gap-1 text-sm">
            <span class="text-ink-2" aria-hidden="true">{{ t('reports.compareLabel') }}</span>
            <SelectField v-model="compare" :options="compareOptions" :label="t('reports.compareLabel')" />
          </div>
          <div class="flex gap-2 border-t border-line pt-4">
            <button
              v-for="f in ['pdf', 'csv'] as const"
              :key="f"
              type="button"
              class="flex min-h-11 flex-1 items-center justify-center gap-1.5 rounded-control bg-accent px-3 text-sm font-semibold text-on-accent disabled:opacity-60"
              :disabled="downloading !== null || !report"
              @click="download(f)"
            >
              <Download :size="16" aria-hidden="true" />
              {{ f === 'pdf' ? t('reports.pdf') : t('reports.csv') }}
            </button>
          </div>
        </template>
        <p v-if="downloadError" class="text-sm" style="color: var(--fault)" role="alert">
          {{ t(downloadError) }}
        </p>
      </Card>
      <div class="flex min-w-0 flex-col gap-3">
        <p v-if="error" class="text-sm" style="color: var(--fault)" role="alert">
          {{ t(error) }}
        </p>
        <template v-if="report">
          <p class="text-sm text-ink-2">
            {{ period }}
            <template v-if="report.today_excluded"> · {{ t('reports.todayExcluded') }} </template>
          </p>
          <ReportBody :report="report" />
        </template>
      </div>
    </div>
  </Page>
</template>
