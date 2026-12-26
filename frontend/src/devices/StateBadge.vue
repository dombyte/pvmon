<script setup lang="ts">
import type { DeviceState } from '@/api/types'
import { stateColor, useStateText } from './state'

defineProps<{ state: DeviceState }>()
const text = useStateText()
</script>

<template>
  <span class="inline-flex items-center gap-1.5 text-sm">
    <span class="size-2.5 rounded-full" :style="{ background: stateColor[state] }" aria-hidden="true" />
    {{ text(state) }}
  </span>
</template>
