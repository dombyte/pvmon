<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useSiteStore } from '@/stores/site'
import HealthButton from '@/health/HealthButton.vue'
import type { QualityNote } from '@/health/model'

/** `range`: the local days the page shows, for its data quality (default today). */
defineProps<{
  title: string
  range?: { from: string; to: string }
  note?: QualityNote
}>()
const { t } = useI18n()
const site = useSiteStore()
</script>

<template>
  <!-- One frame for every page: the header never changes its shape; page controls and
       everything else belong to the content below it. -->
  <div class="mx-auto flex min-h-full w-full max-w-[1600px] flex-col gap-4 px-4 pb-4 md:px-5 md:py-3">
    <header class="flex min-h-12 shrink-0 items-center justify-between gap-3">
      <h1 class="text-[30px] leading-tight font-bold md:text-xl md:font-semibold">{{ title }}</h1>
      <HealthButton :range="range" :note="note" />
    </header>
    <p v-if="site.error" class="text-sm text-fault" role="alert">{{ t(site.error) }}</p>
    <slot />
  </div>
</template>
