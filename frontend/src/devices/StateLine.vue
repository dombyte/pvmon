<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DeviceState } from '@/api/types'
import { formatDateTime, type Lang } from '@/format'
import { useSiteStore } from '@/stores/site'
import { deviceLine } from './line'
import { useStateText } from './state'
import type { LevelAt } from './status'

const props = defineProps<{ state: DeviceState; last: LevelAt | null }>()
const { t, locale } = useI18n()
const site = useSiteStore()
const stateText = useStateText()
const line = computed(() => deviceLine(props.state, props.last))
const text = computed(() => {
  const level = line.value.level
  // The time is when the last warning cleared, not when the device came online.
  if (!level && props.state === 'online' && line.value.since) return t('status.level.ok')
  if (!level) return stateText(props.state)
  // Keys spelled out for the i18n key check.
  return level === 'fault' ? t('status.level.fault') : t('status.level.notice')
})
const since = computed(() => {
  const at = line.value.since
  if (!at || !site.model) return ''
  return t('status.since', { time: formatDateTime(at, locale.value as Lang, site.model.tz) })
})
</script>

<template>
  <span class="flex flex-wrap items-center gap-x-2 text-sm">
    <span class="flex items-center gap-1.5 font-semibold">
      <span class="size-2.5 rounded-full" :style="{ background: line.color }" aria-hidden="true" />
      {{ text }}
    </span>
    <span v-if="since" class="text-ink-2">{{ since }}</span>
  </span>
</template>
