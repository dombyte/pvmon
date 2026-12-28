<script setup lang="ts">
// A card that phones fold to its title, so a long page stays short (spec 11.3).
import { ChevronDown } from '@lucide/vue'
import Card from '@/components/Card.vue'
import { useLayout } from '@/layout/mode'

defineProps<{ title: string }>()
const { phone } = useLayout()
</script>

<template>
  <details v-if="phone" class="glass group rounded-card px-4 py-1">
    <summary class="press-flat flex min-h-11 cursor-pointer list-none items-center justify-between gap-2">
      <h2 class="font-semibold">{{ title }}</h2>
      <ChevronDown
        :size="20"
        class="shrink-0 text-ink-2 transition-transform group-open:rotate-180"
        aria-hidden="true"
      />
    </summary>
    <div class="pt-1 pb-3"><slot /></div>
  </details>
  <Card v-else :title="title" class="min-w-0"><slot /></Card>
</template>
