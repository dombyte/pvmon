<script setup lang="ts">
import { useChannelName } from '@/devices/useChannelName'
import { computed, nextTick, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { ChevronLeft, ChevronRight, TriangleAlert } from '@lucide/vue'
import { fetchDevice, fetchStatusOverview } from '@/api/client'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import { formatChannel } from '@/devices/channel'
import { channelTable } from '@/devices/channels'
import DeviceStatus from '@/devices/DeviceStatus.vue'
import StateLine from '@/devices/StateLine.vue'
import { newest } from '@/devices/status'
import { usePollText } from '@/devices/usePollText'
import { useStatusDays } from '@/devices/useStatusDays'
import { formatDateTime, type Lang } from '@/format'
import { useSiteStore } from '@/stores/site'
import { directed } from '@/overview/power'
import { useDirectionText } from '@/overview/useNodeLabel'
import { useSubscription } from '@/live/useSubscription'

const pollText = usePollText()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const route = useRoute()
const id = computed(() => String(route.params.id ?? ''))
const site = useSiteStore()
const refreshMs = 15_000
const { data: device, error } = usePolled(id, fetchDevice, refreshMs)
const keys = computed(() => device.value?.blocks.flatMap((b) => b.channels.map((c) => c.key)) ?? [])
const { values, connected } = useSubscription(keys)
const table = computed(() =>
  channelTable(device.value?.blocks ?? [], (k) => values.value[k]?.value !== undefined),
)
const { today, days } = useStatusDays()
const statusRefreshMs = 60_000
const status = usePolled(
  () => (days.value[0] ? { start: days.value[0], end: today.value } : null),
  fetchStatusOverview,
  statusRefreshMs,
)
const last = computed(() =>
  newest(status.data.value?.devices.find((s) => s.id === id.value)?.changes ?? []),
)
/** How pvmon reads the device: one line under its values. */
const facts = computed(() => {
  const d = device.value
  if (!d) return ''
  return [
    `${t('devices.profile')}: ${d.profile}`,
    `${t('devices.transport')}: ${d.transport}${d.read ? ` · ${d.read}` : ''}`,
    `${t('devices.interval')}: ${t('devices.every', { n: d.interval_s })}`,
    ...(d.netting ? [`${t('devices.netting')}: ${d.netting}`] : []),
  ].join(' · ')
})
const name = useChannelName()
const direction = useDirectionText()
/** Battery and grid power read like in the device list: "discharging 1.2 kW", no sign. */
function value(c: { key: string; name: string; unit?: string } | undefined, role: string) {
  if (!c) return ''
  const raw = values.value[c.key]?.value
  const unit = values.value[c.key]?.unit ?? c.unit
  if (c.name !== 'power' || (role !== 'grid' && role !== 'battery') || typeof raw !== 'number') {
    return formatChannel(raw, unit, lang.value)
  }
  const power = formatChannel(directed(role, raw).power, unit, lang.value)
  return `${direction(role, raw)} ${power}`.trim()
}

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
    <RouterLink
      :to="{ name: 'devices' }"
      class="flex min-h-11 items-center gap-1 self-start rounded-full bg-fill px-3 text-sm"
    >
      <ChevronLeft :size="16" aria-hidden="true" />{{ t('nav.devices') }}
    </RouterLink>
    <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
    <template v-if="device">
      <Card class="min-w-0">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <p class="text-ink-2">{{ device.vendor }} · {{ device.models.join(', ') }}</p>
          <div class="flex flex-col items-end gap-1">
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
        </div>
        <p v-if="!connected && Object.keys(values).length" class="text-sm text-ink-2" role="status">
          {{ t('devices.disconnected') }}
        </p>
        <h2 class="sr-only">{{ t('devices.channels') }}</h2>
        <!-- A column per meter. -->
        <div class="mt-4 grid grid-cols-[repeat(auto-fit,minmax(min(14rem,100%),1fr))] gap-x-8 gap-y-4">
          <section v-for="r in table.rows" :key="r.block.meter">
            <h3 class="font-semibold">{{ r.block.label }} · {{ t(`roles.${r.block.role}`) }}</h3>
            <dl class="flex flex-col" :class="connected ? '' : 'text-ink-2'">
              <div
                v-for="n in table.columns.filter((c) => r.cells[c])"
                :key="n"
                class="flex min-h-9 items-center justify-between gap-3 border-t border-line text-sm"
              >
                <dt class="text-ink-2">{{ name(n) }}</dt>
                <dd class="font-semibold tabular-nums">{{ value(r.cells[n], r.block.role) }}</dd>
              </div>
            </dl>
          </section>
        </div>
        <details v-if="table.empty.length" class="group mt-3 text-sm text-ink-2">
          <summary class="press-flat flex min-h-9 cursor-pointer items-center gap-1">
            <ChevronRight :size="16" class="group-open:rotate-90" aria-hidden="true" />
            {{ t('devices.emptyChannels') }}
          </summary>
          <p v-for="e in table.empty" :key="e.label" class="py-1">
            {{ e.label }}: {{ e.names.map(name).join(', ') }}
          </p>
        </details>
        <p class="mt-4 border-t border-line pt-3 text-xs break-words text-ink-2">{{ facts }}</p>
        <p v-if="!device.verified" class="mt-2 flex items-start gap-1.5 text-sm" style="color: var(--notice)">
          <TriangleAlert :size="16" class="mt-0.5 shrink-0" aria-hidden="true" />
          {{ t('devices.unverifiedLong') }}
        </p>
      </Card>
      <DeviceStatus :device="device" />
    </template>
  </Page>
</template>
