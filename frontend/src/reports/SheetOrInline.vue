<script setup lang="ts">
// Controls that sit in the bar on wide screens and in a bottom sheet on phones.
import { ref } from 'vue'
import Sheet from '@/components/Sheet.vue'

defineProps<{ sheet: boolean; label: string }>()
const dialog = ref<InstanceType<typeof Sheet> | null>(null)
defineExpose({ show: () => dialog.value?.show() })
</script>

<template>
  <Sheet v-if="sheet" ref="dialog" :label="label" bottom>
    <slot />
  </Sheet>
  <slot v-else />
</template>
