<script setup lang="ts">
// The series toggles of a chart: above it on desktop, below it on phones (spec 11.7).
import { Group, Ungroup } from '@lucide/vue'

export interface SeriesChip {
  id: string
  name: string
  /** Colour token of the series. */
  token: string
  off: boolean
  /** A detail of another series: drawn paler. */
  pale?: boolean
  /** A second button behind the chip that shows its meters one by one. */
  split?: { id: string; label: string; on: boolean }
}

defineProps<{ chips: SeriesChip[] }>()
defineEmits<{ toggle: [id: string]; split: [id: string] }>()
</script>

<template>
  <div class="flex flex-wrap items-center gap-1.5 md:gap-2">
    <template v-for="c in chips" :key="c.id">
      <button
        type="button"
        class="flex min-h-8 items-center gap-1.5 rounded-full border border-line px-2.5 text-xs md:text-sm"
        :class="c.off ? 'toggle-off' : 'bg-tile'"
        :aria-pressed="!c.off"
        @click="$emit('toggle', c.id)"
      >
        <span
          class="size-2.5 rounded-full"
          :class="c.pale ? 'opacity-40' : ''"
          :style="{ background: c.off ? 'var(--line)' : `var(--${c.token})` }"
        />
        {{ c.name }}
      </button>
      <button
        v-if="c.split"
        type="button"
        class="grid size-8 place-items-center rounded-full border border-line text-ink-2 hover:bg-well"
        :aria-pressed="c.split.on"
        :title="c.split.label"
        :aria-label="c.split.label"
        @click="$emit('split', c.split.id)"
      >
        <component :is="c.split.on ? Group : Ungroup" :size="16" aria-hidden="true" />
      </button>
    </template>
  </div>
</template>
