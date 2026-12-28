<script setup lang="ts">
// The modal dialog of the date pickers (spec 11: one look for every picker): centred on
// desktop, a bottom sheet in the compact layout.
import { ref } from 'vue'
import Sheet from '@/components/Sheet.vue'
import { useLayout } from '@/layout/mode'

defineProps<{
  /** Accessible name and dialog heading. */
  label: string
}>()
const { mode } = useLayout()
const dialog = ref<InstanceType<typeof Sheet> | null>(null)
defineExpose({ show: () => dialog.value?.show(), close: () => dialog.value?.close() })
</script>

<template>
  <Sheet
    ref="dialog"
    :label="label"
    :bottom="mode === 'compact'"
    :class="mode === 'compact' ? '' : 'm-auto w-80'"
  >
    <slot />
  </Sheet>
</template>
