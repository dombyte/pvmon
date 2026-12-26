<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LucideIcon } from '@lucide/vue'
import SegmentBar from '@/components/SegmentBar.vue'
import { formatEnergy, formatPercent, type Lang } from '@/format'

export interface SplitPart {
  label: string
  color: string
  icon: LucideIcon
  kwh: number | null
  pct: number | null
}

const props = defineProps<{ title: string; parts: SplitPart[] }>()
const { locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const kwhToWh = 1000
const empty = computed(() => props.parts.every((p) => p.pct == null))
const total = computed(() =>
  empty.value ? null : props.parts.reduce((sum, p) => sum + (p.kwh ?? 0), 0) * kwhToWh,
)
const segments = computed(() =>
  empty.value
    ? []
    : props.parts
        .filter((p) => (p.pct ?? 0) > 0)
        .map((p) => ({ key: p.label, share: p.pct ?? 0, color: p.color, icon: p.icon })),
)
</script>

<template>
  <div>
    <div class="mb-2 flex items-baseline justify-between gap-2 font-semibold">
      <h2>{{ title }} ≈</h2>
      <span class="tabular-nums">{{ formatEnergy(total, lang) }}</span>
    </div>
    <SegmentBar :segments="segments" role="img" :aria-label="title" />
    <ul class="mt-1">
      <li
        v-for="p in parts"
        :key="p.label"
        class="flex min-h-9 items-center justify-between gap-2 border-t border-line first:border-t-0"
      >
        <span class="flex min-w-0 items-center gap-2">
          <span
            class="size-2.5 shrink-0 rounded-full"
            :style="{ background: p.color }"
            aria-hidden="true"
          />
          {{ p.label }}
        </span>
        <span class="shrink-0 tabular-nums">
          <span class="text-ink-2">{{ formatEnergy(p.kwh === null ? null : p.kwh * kwhToWh, lang) }} · </span>
          <span class="font-semibold">{{ formatPercent(p.pct, lang, 1) }}</span>
        </span>
      </li>
    </ul>
  </div>
</template>
