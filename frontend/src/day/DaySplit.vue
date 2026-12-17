<script setup lang="ts">
import { computed } from 'vue'
import { formatEnergy, formatPercent, type Lang } from '@/format'

const props = defineProps<{
  title: string
  total: number
  parts: { name: string; value: number; token: string }[]
  lang: Lang
}>()
const sum = computed(() => props.parts.reduce((s, p) => s + p.value, 0))
const share = (v: number) => (sum.value > 0 ? formatPercent((100 * v) / sum.value, props.lang) : '')
</script>

<template>
  <div class="flex flex-col gap-1.5">
    <div class="flex items-baseline justify-between gap-2 font-semibold">
      <h3>{{ title }}</h3>
      <span class="tabular-nums">{{ formatEnergy(total, lang) }}</span>
    </div>
    <div class="flex h-6 gap-0.5 overflow-hidden rounded-chip" aria-hidden="true">
      <span
        v-for="p in parts"
        v-show="p.value > 0"
        :key="p.name"
        :style="{ flexGrow: p.value, background: `var(--${p.token})` }"
      />
    </div>
    <dl class="text-sm">
      <div v-for="p in parts" :key="p.name" class="flex min-h-8 items-center justify-between gap-2">
        <dt class="flex items-center gap-1.5 text-ink-2">
          <span class="size-2 rounded-full" :style="{ background: `var(--${p.token})` }" />
          {{ p.name }}
        </dt>
        <dd class="font-semibold tabular-nums">{{ formatEnergy(p.value, lang) }} · {{ share(p.value) }}</dd>
      </div>
    </dl>
  </div>
</template>
