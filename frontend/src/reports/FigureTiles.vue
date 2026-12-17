<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Sigma } from '@lucide/vue'
import { figureLook, type Look } from '@/components/figureLook'
import StatTile from '@/components/StatTile.vue'
import type { ReportFigure } from '@/api/types'
import { formatEnergy, formatNumber, formatPercent, type Lang } from '@/format'
import { figureLabel } from './labels'

const props = defineProps<{ figures: ReportFigure[]; compared: boolean }>()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const kwhToWh = 1000

const value = (f: ReportFigure, v: number | null) =>
  f.kind === 'ratio'
    ? formatPercent(v, lang.value, 1)
    : formatEnergy(v == null ? null : v * kwhToWh, lang.value)

/** "+12,3 %" for energy, "+4,0 Pkt." for ratios; the color says whether it is better. */
function change(f: ReportFigure): { text: string; color: string; arrow: string } {
  const v = f.kind === 'ratio' ? f.change : f.change_pct
  if (v == null) return { text: t('reports.noBase'), color: 'var(--ink-2)', arrow: '' }
  const shown = Math.round(v * 10) / 10 // the digit shown decides the color
  const sign = shown > 0 ? '+' : ''
  const text =
    f.kind === 'ratio'
      ? `${sign}${formatNumber(v, lang.value, 1, 1)} ${t('reports.points')}`
      : `${sign}${formatPercent(v, lang.value, 1)}`
  const arrow = shown > 0 ? '▲' : shown < 0 ? '▼' : ''
  if (shown === 0 || f.better === 'neutral') return { text, color: 'var(--ink-2)', arrow }
  const better = shown > 0 === (f.better === 'higher')
  return { text, color: better ? 'var(--better)' : 'var(--fault)', arrow }
}
const looks: Partial<Record<string, Look>> = figureLook
const other: Look = { icon: Sigma, token: 'ink-2' }
const full = 100
/**
 * This period solid, the earlier one (`base`) hatched, on a common scale. `compared` is
 * this period limited to the days the change uses, so it matches the change.
 */
function bars(f: ReportFigure) {
  const now = f.compared ?? f.value
  if (now === null || f.base === null) return null
  const max = f.kind === 'ratio' ? full : Math.max(now, f.base)
  const width = (v: number) => `${max > 0 ? (full * Math.max(v, 0)) / max : 0}%`
  return { now: width(now), was: width(f.base) }
}
const tiles = computed(() =>
  props.figures.map((f) => ({
    id: f.id,
    label: figureLabel(t, f.id),
    value: value(f, f.value),
    change: change(f),
    ...(looks[f.id] ?? other),
    meter: f.kind === 'ratio' && !props.compared ? f.value : null,
    bars: bars(f),
    before: f.base === null ? '' : t('reports.before', { value: value(f, f.base) }),
  })),
)
</script>

<template>
  <div class="grid grid-cols-[repeat(2,minmax(0,1fr))] gap-3 min-[1024px]:grid-cols-4">
    <StatTile
      v-for="f in tiles"
      :key="f.id"
      :label="f.label"
      :value="f.value"
      :icon="f.icon"
      :token="f.token"
      :meter="f.meter"
    >
      <template v-if="compared">
        <div v-if="f.bars" class="mt-2 flex flex-col gap-1" :style="{ '--c': `var(--${f.token})` }">
          <span class="bar" :style="{ width: f.bars.now }" />
          <span class="bar was" :style="{ width: f.bars.was }" />
        </div>
        <p class="mt-1.5 flex flex-wrap justify-between gap-x-2 text-xs tabular-nums">
          <span class="text-ink-2">{{ f.before }}</span>
          <span class="font-semibold" :style="{ color: f.change.color }">
            <span v-if="f.change.arrow" class="mr-1" aria-hidden="true">{{ f.change.arrow }}</span>
            <span>{{ f.change.text }}</span>
          </span>
        </p>
      </template>
    </StatTile>
  </div>
</template>

<style scoped>
.bar {
  display: block;
  height: 6px;
  border-radius: 6px;
  background: var(--c);
}
.was {
  background: repeating-linear-gradient(
    135deg,
    color-mix(in srgb, var(--c) 55%, transparent) 0 3px,
    color-mix(in srgb, var(--c) 18%, transparent) 3px 6px
  );
}
</style>
