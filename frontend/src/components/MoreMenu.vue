<script setup lang="ts">
// The compact "More" menu (spec 11.3): the fifth item of the bottom bar opens a small
// popover above it. It closes with a click beside it, Escape or navigation.
import { ChevronRight, Ellipsis } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { isActive, moreNav } from '@/layout/nav'

const { t } = useI18n()
const route = useRoute()
const dialog = ref<HTMLDialogElement | null>(null)
const open = ref(false)
// Only its pages mark the item: an open menu beside a marked tab would show two.
const active = computed(() => moreNav.some((i) => isActive(i, route.path)))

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
    class="tab"
    :class="active ? 'tab-on' : ''"
    aria-haspopup="dialog"
    :aria-expanded="open"
    @click="show"
  >
    <Ellipsis :size="26" aria-hidden="true" />
    <span>{{ t('nav.more') }}</span>
  </button>
  <!-- autofocus: the dialog takes the focus, so a tap marks no row with a ring. -->
  <dialog
    ref="dialog"
    autofocus
    tabindex="-1"
    class="more-menu glass p-0 text-ink"
    :aria-label="t('nav.more')"
    @click.self="close"
    @close="open = false"
  >
    <nav v-if="open" :aria-label="t('nav.more')" class="flex flex-col px-4 py-1">
      <RouterLink
        v-for="item in moreNav"
        :key="item.to"
        :to="item.to"
        :aria-current="isActive(item, route.path) ? 'page' : undefined"
        class="flex min-h-11 items-center justify-between gap-3 border-t border-line text-base
          first:border-t-0 aria-[current]:font-semibold aria-[current]:text-accent"
      >
        {{ t(item.labelKey) }}
        <ChevronRight :size="16" class="text-ink-2" aria-hidden="true" />
      </RouterLink>
    </nav>
  </dialog>
</template>

<style scoped>
/* Above the bottom bar, at its "More" item; the page stays undimmed. */
.more-menu {
  width: min(14.5rem, calc(100vw - 1.5rem));
  max-height: calc(100dvh - 6rem - var(--safe-top) - var(--safe-bottom));
  margin: auto max(0.625rem, var(--safe-right)) calc(5.25rem + var(--safe-bottom)) auto;
  border-radius: 18px;
  box-shadow: 0 12px 40px rgb(0 0 0 / 0.3);
}
.more-menu::backdrop {
  background: transparent;
}
</style>
