<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { isActive, type NavItem } from '@/layout/nav'

/**
 * `stacked` is a bottom bar item. `mini` shows the icon only (collapsed sidebar); the name
 * stays for screen readers.
 */
const props = defineProps<{ item: NavItem; stacked?: boolean; mini?: boolean }>()
const { t } = useI18n()
const route = useRoute()
const active = computed(() => isActive(props.item, route.path))
const name = computed(() => t((props.stacked && props.item.shortKey) || props.item.labelKey))
const look = computed(() => {
  if (props.stacked) return ['tab', active.value ? 'tab-on' : '']
  return [
    'flex min-h-11 items-center gap-3 rounded-control px-3 text-base font-medium',
    props.mini ? 'justify-center' : '',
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
    <component :is="item.icon" :size="stacked ? 26 : 20" aria-hidden="true" />
    <span :class="mini ? 'sr-only' : ''">{{ name }}</span>
  </RouterLink>
</template>
