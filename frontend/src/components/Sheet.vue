<script setup lang="ts">
// The one modal dialog: a bottom sheet with `bottom`, else a box with a close button (the
// parent's class places it). The dialog takes the focus itself (autofocus), so opening by
// tap marks no button with a ring; Tab still reaches them. Content exists only while open.
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { X } from '@lucide/vue'
import SheetDone from '@/components/SheetDone.vue'
import SheetHandle from '@/components/SheetHandle.vue'

defineProps<{
  /** Accessible name and heading. */
  label: string
  bottom: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const dialog = ref<HTMLDialogElement | null>(null)
const open = ref(false)

function show(): void {
  if (dialog.value?.open) return
  open.value = true
  dialog.value?.showModal()
}
function close(): void {
  dialog.value?.close()
}
/** Also after Escape and a swipe, which close the dialog themselves. */
function closed(): void {
  open.value = false
  emit('close')
}
defineExpose({ show, close })
</script>

<template>
  <dialog
    ref="dialog"
    autofocus
    tabindex="-1"
    class="glass p-0 text-ink"
    :class="bottom ? 'bottom-sheet' : 'rounded-card'"
    :aria-label="label"
    @click.self="close"
    @close="closed"
  >
    <SheetHandle v-if="bottom" />
    <div v-if="open" class="flex flex-col gap-3 p-4">
      <!-- Stays on top while the sheet scrolls; the handle above it is 13 px high. -->
      <div
        class="sticky z-10 -m-4 mb-0 flex items-center justify-between gap-3 bg-card-solid p-4 pb-1"
        :class="bottom ? 'top-[13px]' : 'top-0'"
      >
        <h2 class="text-lg font-semibold">{{ label }}</h2>
        <button
          v-if="!bottom"
          type="button"
          class="-my-2 -mr-2 grid size-11 shrink-0 place-items-center rounded-control text-ink-2 hover:bg-well"
          :aria-label="t('common.close')"
          @click="close"
        >
          <X :size="20" aria-hidden="true" />
        </button>
      </div>
      <slot />
      <SheetDone v-if="bottom" @click="close" />
    </div>
  </dialog>
</template>
