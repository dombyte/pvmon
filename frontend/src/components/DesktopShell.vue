<script setup lang="ts">
import { PanelLeftClose, PanelLeftOpen } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { desktopNav } from '@/layout/nav'
import { usePreferencesStore } from '@/stores/preferences'
import NavLink from './NavLink.vue'

const { t } = useI18n()
const prefs = usePreferencesStore()
const toggleText = computed(() => (prefs.sidebarMini ? t('nav.expand') : t('nav.collapse')))
</script>

<template>
  <div class="flex h-full">
    <!-- Full height; it scrolls only in a window too low for its own content. Icons keep
         their place while the width animates; the faded names stay for screen readers. -->
    <aside
      class="flex h-full shrink-0 flex-col gap-1 overflow-x-hidden overflow-y-auto border-r
        border-line bg-card-solid p-3 transition-[width] duration-200"
      :class="prefs.sidebarMini ? 'w-18' : 'w-58'"
    >
      <p class="flex min-h-11 items-center gap-2.5 px-2.5 text-lg font-semibold whitespace-nowrap">
        <img src="/icon.svg" alt="" class="size-7 shrink-0" />
        <span class="transition-opacity" :class="prefs.sidebarMini ? 'opacity-0' : ''">
          {{ t('app.name') }}
        </span>
      </p>
      <nav :aria-label="t('nav.main')" class="flex flex-col gap-1">
        <NavLink
          v-for="item in desktopNav"
          :key="item.to"
          :item="item"
          :mini="prefs.sidebarMini"
        />
      </nav>
      <!-- At the bottom, away from the pages, so it is not hit by accident. -->
      <button
        type="button"
        class="mt-auto flex min-h-11 shrink-0 items-center gap-3 overflow-hidden rounded-control
          px-3.5 whitespace-nowrap text-ink-2 hover:bg-well"
        :title="toggleText"
        :aria-label="toggleText"
        :aria-expanded="!prefs.sidebarMini"
        @click="prefs.sidebarMini = !prefs.sidebarMini"
      >
        <component
          :is="prefs.sidebarMini ? PanelLeftOpen : PanelLeftClose"
          :size="20"
          class="shrink-0"
          aria-hidden="true"
        />
        <span
          class="transition-opacity"
          :class="prefs.sidebarMini ? 'opacity-0' : ''"
          aria-hidden="true"
        >
          {{ toggleText }}
        </span>
      </button>
    </aside>
    <main class="relative min-w-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]">
      <slot />
    </main>
  </div>
</template>
