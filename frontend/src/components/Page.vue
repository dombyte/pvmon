<script setup lang="ts">
defineProps<{ title: string }>()
</script>

<template>
  <!-- One frame for every page: the header never changes its shape; page controls and
       everything else belong to the content below it. -->
  <div class="flex min-h-full flex-col gap-3 px-4 pb-4 md:py-3 md:pr-5 md:pl-2">
    <header class="flex min-h-12 shrink-0 items-center justify-between gap-3">
      <h1 class="text-xl font-semibold">{{ title }}</h1>
    </header>
    <slot />
  </div>
</template>
