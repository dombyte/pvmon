<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { isActive, type NavItem } from '@/layout/nav'

/**
 * `stacked` is a bottom bar item. `mini` fades the name out (collapsed sidebar); it stays
 * for screen readers.
 */
const props = defineProps<{ item: NavItem; stacked?: boolean; mini?: boolean }>()
const { t } = useI18n()
const route = useRoute()
const active = computed(() => isActive(props.item, route.path))
const name = computed(() => t((props.stacked && props.item.shortKey) || props.item.labelKey))
const look = computed(() => {
  if (props.stacked) return ['tab', active.value ? 'tab-on' : '']
  return [
    'flex min-h-11 shrink-0 items-center gap-3 overflow-hidden rounded-control px-3.5 text-base',
    'font-medium whitespace-nowrap',
    active.value ? 'side-on' : 'text-ink-2 hover:bg-well',
  ]
})
</script>

<template>
  <RouterLink
    :to="item.to"
    :aria-current="active ? 'page' : undefined"
    :title="mini ? name : undefined"
    :class="look"
  >
    <component :is="item.icon" :size="stacked ? 26 : 20" class="shrink-0" aria-hidden="true" />
    <span :class="stacked ? '' : ['transition-opacity', mini ? 'opacity-0' : '']">{{ name }}</span>
  </RouterLink>
</template>
