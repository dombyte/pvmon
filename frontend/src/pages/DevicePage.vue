<script setup lang="ts">
import { computed, nextTick, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { ChevronLeft } from '@lucide/vue'
import { fetchDevice, fetchStatusOverview } from '@/api/client'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import DeviceStatus from '@/devices/DeviceStatus.vue'
import DeviceValues from '@/devices/DeviceValues.vue'
import StateLine from '@/devices/StateLine.vue'
import { usePollText } from '@/devices/usePollText'
import { useStatusDays } from '@/devices/useStatusDays'
import { formatDateTime, type Lang } from '@/format'
import { useSiteStore } from '@/stores/site'

const pollText = usePollText()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const route = useRoute()
const id = computed(() => String(route.params.id ?? ''))
const site = useSiteStore()
const refreshMs = 15_000
const { data: device, error } = usePolled(id, fetchDevice, refreshMs)
const { today, days } = useStatusDays()
const statusRefreshMs = 60_000
const status = usePolled(
  () => (days.value[0] ? { start: days.value[0], end: today.value } : null),
  fetchStatusOverview,
  statusRefreshMs,
)
const last = computed(
  () => status.data.value?.devices.find((s) => s.id === id.value)?.last ?? null,
)
// A day in the device list (#status) scrolls to the status once the device is loaded.
let scrolled = false
watch(device, async (d) => {
  if (!d || scrolled || route.hash !== '#status') return
  scrolled = true
  await nextTick()
  document.getElementById('status')?.scrollIntoView({ block: 'start' })
})
</script>

<template>
  <Page :title="device?.id ?? id">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
      <RouterLink
        :to="{ name: 'devices' }"
        class="flex min-h-11 items-center gap-1 rounded-control bg-fill px-3 text-sm"
      >
        <ChevronLeft :size="16" aria-hidden="true" />{{ t('nav.devices') }}
      </RouterLink>
      <template v-if="device">
        <p class="min-w-0 flex-1 text-ink-2">{{ device.vendor }} · {{ device.models.join(', ') }}</p>
        <div class="ml-auto flex flex-col items-end gap-1">
          <StateLine :state="device.state" :last="last" />
          <p v-if="device.last_poll" class="text-sm text-ink-2">
            {{ t('devices.lastPoll') }}:
            <span :style="device.last_poll.ok ? undefined : { color: 'var(--fault)' }">
              {{ pollText(device.last_poll) }}
            </span>
            <template v-if="site.model">
              ·
              {{ formatDateTime(device.last_poll.at, lang, site.model.tz, { timeStyle: 'medium' }) }}
            </template>
          </p>
        </div>
      </template>
    </div>
    <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
    <template v-if="device">
      <DeviceValues :device="device" />
      <DeviceStatus :device="device" />
    </template>
  </Page>
</template>
