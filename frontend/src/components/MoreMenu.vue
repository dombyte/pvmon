<script setup lang="ts">
// The compact "More" menu (spec 11.3): the fifth item of the bottom bar opens a small
// popover above it. It closes with its button, a click beside it, Escape or navigation.
import { Ellipsis, X } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { isActive, moreNav } from '@/layout/nav'
import NavLink from './NavLink.vue'
import StatusCard from './StatusCard.vue'

const { t } = useI18n()
const route = useRoute()
const dialog = ref<HTMLDialogElement | null>(null)
const open = ref(false)
const active = computed(() => open.value || moreNav.some((i) => isActive(i, route.path)))

function show(): void {
  open.value = true
  dialog.value?.showModal()
}
function close(): void {
  dialog.value?.close()
  open.value = false
}
watch(() => route.fullPath, close)
</script>

<template>
  <button
    type="button"
    class="flex min-h-11 flex-1 flex-col items-center justify-center gap-0.5 rounded-control px-2 py-1 text-xs font-medium"
    :class="active ? 'toggle-on' : 'text-ink-2'"
    aria-haspopup="dialog"
    :aria-expanded="open"
    @click="show"
  >
    <Ellipsis :size="22" aria-hidden="true" />
    <span>{{ t('nav.more') }}</span>
  </button>
  <dialog
    ref="dialog"
    class="more-menu glass-solid rounded-card p-0 text-ink"
    :aria-label="t('nav.more')"
    @click.self="close"
    @close="open = false"
  >
    <div v-if="open" class="flex flex-col gap-3 p-3">
      <div class="flex items-center justify-between">
        <h2 class="px-1 text-lg font-semibold">{{ t('nav.more') }}</h2>
        <button
          type="button"
          class="grid size-11 place-items-center rounded-control text-ink-2 hover:bg-well"
          :aria-label="t('common.close')"
          @click="close"
        >
          <X :size="20" aria-hidden="true" />
        </button>
      </div>
      <nav :aria-label="t('nav.more')" class="flex gap-2">
        <NavLink v-for="item in moreNav" :key="item.to" :item="item" stacked />
      </nav>
      <StatusCard />
    </div>
  </dialog>
</template>

<style scoped>
/* Above the bottom bar, at its "More" item. */
.more-menu {
  width: min(19rem, calc(100vw - 1.5rem));
  max-height: calc(100dvh - 6rem - var(--safe-top) - var(--safe-bottom));
  margin: auto max(0.75rem, var(--safe-right)) calc(4.5rem + var(--safe-bottom)) auto;
}
.more-menu::backdrop {
  background: rgb(0 0 0 / 0.28);
}
</style>
