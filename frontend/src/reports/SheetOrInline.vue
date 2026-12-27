<script setup lang="ts">
// Controls that sit in the bar on wide screens and in a bottom sheet on phones.
import { ref } from 'vue'
import SheetDone from '@/components/SheetDone.vue'
import SheetHandle from '@/components/SheetHandle.vue'

defineProps<{ sheet: boolean; label: string }>()
const dialog = ref<HTMLDialogElement | null>(null)
defineExpose({ show: () => dialog.value?.showModal() })
</script>

<template>
  <dialog
    v-if="sheet"
    ref="dialog"
    autofocus
    tabindex="-1"
    class="bottom-sheet glass p-0 text-ink"
    :aria-label="label"
    @click.self="dialog?.close()"
  >
    <SheetHandle />
    <div class="flex flex-col gap-3 p-4 pb-[calc(1rem+var(--safe-bottom))]">
      <h2 class="text-base font-semibold">{{ label }}</h2>
      <slot />
      <SheetDone @click="dialog?.close()" />
    </div>
  </dialog>
  <slot v-else />
</template>
