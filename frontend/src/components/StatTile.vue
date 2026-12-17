<script setup lang="ts">
// One figure: a role icon beside its name, the number large, the unit small, and a meter
// for a share of 100 %.
import { computed } from 'vue'
import type { LucideIcon } from '@lucide/vue'

const props = defineProps<{
  label: string
  /** Formatted value with its unit. */
  value: string
  icon: LucideIcon
  /** Colour token of the role. */
  token: string
  /** 0..100 draws the meter. */
  meter?: number | null
}>()
const parts = computed(() => {
  const m = /^(.*)\s(\S+)$/.exec(props.value)
  return m ? { number: m[1], unit: m[2] } : { number: props.value, unit: '' }
})
</script>

<template>
  <div class="glass min-w-0 rounded-card px-3.5 py-3">
    <p class="flex items-center gap-1.5 text-sm text-ink-2">
      <component
        :is="icon"
        :size="15"
        class="shrink-0"
        :style="{ color: `var(--${token})` }"
        aria-hidden="true"
      />
      <span class="truncate">{{ label }}</span>
    </p>
    <p class="mt-0.5 text-xl font-semibold tabular-nums">
      {{ parts.number }} <span class="text-sm font-normal">{{ parts.unit }}</span>
    </p>
    <span v-if="meter != null" class="mt-1.5 block h-1 rounded-full bg-fill" aria-hidden="true">
      <span
        class="block h-full rounded-full"
        :style="{ width: `${Math.min(Math.max(meter, 0), 100)}%`, background: `var(--${token})` }"
      />
    </span>
    <slot />
  </div>
</template>
