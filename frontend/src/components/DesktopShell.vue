<script setup lang="ts">
import { PanelLeftClose, PanelLeftOpen } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { desktopNav } from '@/layout/nav'
import { usePreferencesStore } from '@/stores/preferences'
import NavLink from './NavLink.vue'
import StatusCard from './StatusCard.vue'

const { t } = useI18n()
const prefs = usePreferencesStore()
const toggleText = computed(() => (prefs.sidebarMini ? t('nav.expand') : t('nav.collapse')))
</script>

<template>
  <div class="flex h-full">
    <aside class="h-full shrink-0 p-3" :class="prefs.sidebarMini ? 'w-21' : 'w-62'">
      <!-- Full height; it scrolls only in a window too low for its own content. -->
      <div class="glass flex h-full flex-col gap-1 overflow-y-auto rounded-card p-2">
        <div
          class="flex items-center"
          :class="prefs.sidebarMini ? 'justify-center' : 'justify-between'"
        >
          <p v-if="!prefs.sidebarMini" class="px-3 text-lg font-semibold">{{ t('app.name') }}</p>
          <button
            type="button"
            class="grid size-11 place-items-center rounded-control text-ink-2 hover:bg-well"
            :title="toggleText"
            :aria-label="toggleText"
            @click="prefs.sidebarMini = !prefs.sidebarMini"
          >
            <component
              :is="prefs.sidebarMini ? PanelLeftOpen : PanelLeftClose"
              :size="20"
              aria-hidden="true"
            />
          </button>
        </div>
        <nav :aria-label="t('nav.main')" class="flex flex-col gap-1">
          <NavLink
            v-for="item in desktopNav"
            :key="item.to"
            :item="item"
            :mini="prefs.sidebarMini"
          />
        </nav>
        <StatusCard v-if="!prefs.sidebarMini" class="mt-auto" />
      </div>
    </aside>
    <main class="min-w-0 flex-1 overflow-y-auto">
      <slot />
    </main>
  </div>
</template>
