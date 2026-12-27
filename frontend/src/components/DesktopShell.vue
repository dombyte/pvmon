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
    <!-- Full height; it scrolls only in a window too low for its own content. -->
    <aside
      class="flex h-full shrink-0 flex-col gap-1 overflow-y-auto border-r border-line bg-card-solid p-3"
      :class="prefs.sidebarMini ? 'w-18' : 'w-58'"
    >
      <p
        class="flex min-h-11 items-center gap-2.5 px-2 text-lg font-semibold"
        :class="prefs.sidebarMini ? 'justify-center' : ''"
      >
        <img src="/icon.svg" alt="" class="size-7 shrink-0" />
        <span :class="prefs.sidebarMini ? 'sr-only' : ''">{{ t('app.name') }}</span>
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
        class="mt-auto flex min-h-11 shrink-0 items-center gap-3 rounded-control px-3 text-ink-2 hover:bg-well"
        :class="prefs.sidebarMini ? 'justify-center' : ''"
        :title="toggleText"
        :aria-label="toggleText"
        @click="prefs.sidebarMini = !prefs.sidebarMini"
      >
        <component
          :is="prefs.sidebarMini ? PanelLeftOpen : PanelLeftClose"
          :size="20"
          aria-hidden="true"
        />
        <span v-if="!prefs.sidebarMini" aria-hidden="true">{{ toggleText }}</span>
      </button>
    </aside>
    <main class="relative min-w-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]">
      <slot />
    </main>
  </div>
</template>
