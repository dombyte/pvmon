<script setup lang="ts">
// A battery filled to the state of charge; amber when low, red when nearly empty.
import { computed } from 'vue'

const props = defineProps<{ soc: number | undefined }>()
const fill = computed(() => {
  const s = props.soc ?? 0
  if (s < 15) return 'var(--fault)'
  return s < 30 ? 'var(--notice)' : 'var(--battery)'
})
const inner = 20
const width = computed(() => (inner * Math.min(100, Math.max(0, props.soc ?? 0))) / 100)
</script>

<template>
  <svg width="28" height="15" viewBox="0 0 28 15" class="shrink-0" aria-hidden="true">
    <rect x="1" y="1" width="23" height="13" rx="3.5" fill="none" stroke="var(--ink-2)" stroke-width="1.5" />
    <path d="M26 5v5" stroke="var(--ink-2)" stroke-width="2.5" stroke-linecap="round" />
    <rect x="2.5" y="2.5" :width="width" height="10" rx="2" :fill="fill" />
  </svg>
</template>
