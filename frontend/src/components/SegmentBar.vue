<script setup lang="ts">
// One stacked share bar (spec 11.6): every segment carries the icon of what it stands for.
import type { LucideIcon } from '@lucide/vue'

interface Segment {
  key: string
  share: number
  /** CSS colour of the segment. */
  color: string
  icon: LucideIcon
  /** Accessible name; with it the segment is a button. */
  label?: string
}

defineProps<{ segments: Segment[] }>()
defineEmits<{ select: [key: string] }>()
/** The icon is a dark tone of the segment colour: readable on both schemes. */
const dark = (color: string) => `color-mix(in srgb, ${color} 40%, black)`
</script>

<template>
  <div class="flex h-7 gap-0.5 overflow-hidden rounded-chip bg-well">
    <component
      :is="s.label ? 'button' : 'span'"
      v-for="s in segments"
      :key="s.key"
      :type="s.label ? 'button' : undefined"
      class="press-flat segment grid min-w-5 place-items-center"
      :style="{ flexGrow: s.share, flexBasis: 0, background: s.color }"
      :aria-label="s.label"
      @click="s.label && $emit('select', s.key)"
    >
      <component
        :is="s.icon"
        :size="16"
        class="seg-icon"
        :style="{ color: dark(s.color) }"
        aria-hidden="true"
      />
    </component>
  </div>
</template>

<style scoped>
.segment {
  container-type: inline-size;
  transition: flex-grow 0.6s ease;
}
/* A small share keeps its icon, smaller, so it does not look bigger than it is. */
@container (max-width: 25.9px) {
  .seg-icon {
    width: 12px;
    height: 12px;
  }
}
</style>
