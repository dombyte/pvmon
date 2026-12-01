<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatEnergy, formatPercent, type Lang } from '@/format'

export interface SplitPart {
  label: string
  color: string
  kwh: number
  pct: number | null
}

const props = defineProps<{ title: string; parts: SplitPart[] }>()
const { locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const kwhToWh = 1000
const empty = computed(() => props.parts.every((p) => p.pct == null))
const total = computed(() =>
  empty.value ? null : props.parts.reduce((sum, p) => sum + p.kwh, 0) * kwhToWh,
)
</script>

<template>
  <div>
    <div class="mb-2 flex items-baseline justify-between gap-2 font-semibold">
      <h3>{{ title }} ≈</h3>
      <span class="tabular-nums">{{ formatEnergy(total, lang) }}</span>
    </div>
    <div
      class="flex h-10 gap-0.5 overflow-hidden rounded-control bg-well md:h-14"
      role="img"
      :aria-label="title"
    >
      <template v-if="!empty">
        <span
          v-for="p in parts"
          :key="p.label"
          :style="{ width: `${p.pct ?? 0}%`, background: p.color }"
        />
      </template>
    </div>
    <ul class="mt-2 grid grid-cols-3 gap-3">
      <li v-for="p in parts" :key="p.label" class="min-w-0">
        <span class="flex items-center gap-1.5 text-xs text-ink-2">
          <span
            class="size-2.5 shrink-0 rounded-full"
            :style="{ background: p.color }"
            aria-hidden="true"
          />
          {{ p.label }}
        </span>
        <span class="block text-lg font-bold tabular-nums md:text-xl">
          {{ formatPercent(p.pct, lang, 1) }}
        </span>
        <span class="block text-xs text-ink-2 tabular-nums">
          {{ formatEnergy(p.kwh * kwhToWh, lang) }}
        </span>
      </li>
    </ul>
  </div>
</template>
