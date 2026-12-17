<script setup lang="ts">
// The mark before a series name (spec 11.9): a filled dot, or a ring for energy that is
// given away or stored (feed-in, battery charging).
import { computed } from 'vue'

const props = defineProps<{ token: string; series: string }>()
const ring = computed(() => ['site/grid_out', 'site/battery_in'].includes(props.series))
const color = computed(() => `var(--${props.token === 'neutral' ? 'ink-2' : props.token})`)
</script>

<template>
  <span
    class="size-2.5 shrink-0 rounded-full border-2"
    :style="{ borderColor: color, background: ring ? 'transparent' : color }"
    aria-hidden="true"
  />
</template>
