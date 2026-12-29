<script setup lang="ts">
// Floats over the page, so that nothing moves when a new version appears (spec 11.11). Login
// and setup have no free edge: there it takes its own room below them and covers nothing.
import { RefreshCw } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useLayout } from '@/layout/mode'
import { useVersionStore } from '@/stores/version'

const { t } = useI18n()
const { mode } = useLayout()
const version = useVersionStore()
const route = useRoute()
const place = computed(() => {
  if (route.meta.bare) return 'mx-auto mt-3 mb-[max(0.75rem,var(--safe-bottom))] w-[calc(100%-1.5rem)] max-w-sm shrink-0'
  if (mode.value === 'compact') return 'update-notice-compact fixed inset-x-3 mx-auto max-w-sm'
  return 'fixed right-5 bottom-5 w-90'
})
</script>

<template>
  <Transition name="pop">
    <div
      v-if="version.banner"
      role="status"
      class="update-notice float z-20 flex flex-col gap-3 rounded-card p-4"
      :class="place"
    >
      <div class="flex gap-3">
        <span class="toggle-on grid size-9 shrink-0 place-items-center rounded-full">
          <RefreshCw :size="18" aria-hidden="true" />
        </span>
        <div>
          <p class="font-semibold">{{ t('update.title') }}</p>
          <p class="text-sm text-ink-2">
            {{ version.unavailable ? t('update.unavailable') : t('update.hint') }}
          </p>
          <p class="text-xs text-ink-2">
            {{ t('update.version', { version: version.serverVersion }) }}
          </p>
        </div>
      </div>
      <div class="flex justify-end gap-2">
        <button type="button" class="min-h-11 rounded-control bg-fill px-4" @click="version.dismiss()">
          {{ t('update.later') }}
        </button>
        <button
          type="button"
          class="min-h-11 rounded-control bg-accent px-4 font-semibold text-on-accent"
          @click="version.update()"
        >
          {{ t('update.reload') }}
        </button>
      </div>
    </div>
  </Transition>
</template>
