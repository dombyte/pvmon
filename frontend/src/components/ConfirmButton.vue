<script setup lang="ts">
import { ref } from 'vue'

// A destructive action in two steps instead of a browser dialog: the first click asks,
// the second one acts; leaving the button cancels. `question` names what is lost.
defineProps<{ label: string; question: string; disabled?: boolean }>()
const emit = defineEmits<{ confirm: [] }>()
const asking = ref(false)

/** A double-click or double tap is one decision, not two. */
const settleMs = 500
let askedAt = 0

function click(event: MouseEvent): void {
  if (!asking.value) {
    askedAt = event.timeStamp
    asking.value = true
    return
  }
  if (event.timeStamp - askedAt < settleMs) return
  asking.value = false
  emit('confirm')
}
</script>

<template>
  <button
    type="button"
    class="min-h-11 rounded-control px-3 text-sm font-medium disabled:opacity-60"
    :class="asking ? 'bg-fault font-semibold text-on-accent' : 'text-ink-2 hover:bg-well'"
    :disabled="disabled"
    @click="click"
    @keydown.enter="(e: KeyboardEvent) => e.repeat && e.preventDefault()"
    @blur="asking = false"
  >
    {{ asking ? question : label }}
  </button>
</template>
