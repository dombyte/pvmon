<script setup lang="ts">
import { useChannelName } from '@/devices/useChannelName'
import { computed, nextTick, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { ChevronLeft, TriangleAlert } from '@lucide/vue'
import { fetchDevice } from '@/api/client'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import { formatChannel } from '@/devices/channel'
import { channelTable } from '@/devices/channels'
import DeviceStatus from '@/devices/DeviceStatus.vue'
import StateBadge from '@/devices/StateBadge.vue'
import { usePollText } from '@/devices/usePollText'
import { formatDateTime, type Lang } from '@/format'
import { useSiteStore } from '@/stores/site'
import { useSubscription } from '@/live/useSubscription'
import { useLayout } from '@/layout/mode'

const pollText = usePollText()
const { t, locale } = useI18n()
const { phone } = useLayout()
const lang = computed(() => locale.value as Lang)
const route = useRoute()
const id = computed(() => String(route.params.id ?? ''))
const site = useSiteStore()
const refreshMs = 15_000
const { data: device, error } = usePolled(id, fetchDevice, refreshMs)
const keys = computed(() => device.value?.blocks.flatMap((b) => b.channels.map((c) => c.key)) ?? [])
const { values } = useSubscription(keys)
const table = computed(() =>
  channelTable(device.value?.blocks ?? [], (k) => values.value[k]?.value !== undefined),
)
const name = useChannelName()
const value = (c: { key: string; unit?: string } | undefined) =>
  c ? formatChannel(values.value[c.key]?.value, values.value[c.key]?.unit ?? c.unit, lang.value) : ''

// A link from the status page (#status) scrolls to the status once the device is loaded.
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
    <p v-if="error" class="text-sm" style="color: var(--fault)">{{ t(error) }}</p>
    <div
      v-if="device"
      class="grid grid-cols-1 gap-4 min-[1024px]:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]"
    >
      <Card class="min-w-0" :title="t('devices.channels')">
        <div v-if="!phone" class="overflow-x-auto" tabindex="0" :aria-label="t('devices.channels')">
          <table class="w-full text-sm whitespace-nowrap">
            <!-- A column per meter: a device has few meters but many channels. -->
            <thead>
              <tr class="border-b border-line">
                <th scope="col" class="py-2 text-left font-normal text-ink-2">
                  {{ t('devices.meter') }}
                </th>
                <th v-for="r in table.rows" :key="r.block.meter" scope="col" class="pl-4 text-right">
                  {{ r.block.label }}
                  <span class="block text-xs font-normal text-ink-2">
                    {{ t(`roles.${r.block.role}`) }}
                  </span>
                </th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="n in table.columns" :key="n" class="border-b border-line last:border-0">
                <th scope="row" class="py-2 text-left font-normal text-ink-2">{{ name(n) }}</th>
                <td
                  v-for="r in table.rows"
                  :key="r.block.meter"
                  class="pl-4 text-right font-semibold tabular-nums"
                >
                  {{ value(r.cells[n]) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <template v-else>
          <section v-for="r in table.rows" :key="r.block.meter" class="mb-4 last:mb-0">
            <h3 class="font-semibold">{{ r.block.label }} · {{ t(`roles.${r.block.role}`) }}</h3>
            <dl class="flex flex-col">
              <div
                v-for="n in table.columns.filter((c) => r.cells[c])"
                :key="n"
                class="flex min-h-9 items-center justify-between gap-3 border-t border-line text-sm"
              >
                <dt class="text-ink-2">{{ name(n) }}</dt>
                <dd class="font-semibold tabular-nums">{{ value(r.cells[n]) }}</dd>
              </div>
            </dl>
          </section>
        </template>
        <details v-if="table.empty.length" class="mt-3 text-sm text-ink-2">
          <summary class="flex min-h-9 cursor-pointer items-center">
            {{ t('devices.emptyChannels') }}
          </summary>
          <p v-for="e in table.empty" :key="e.label" class="py-1">
            {{ e.label }}: {{ e.names.map(name).join(', ') }}
          </p>
        </details>
      </Card>
      <Card :title="t('devices.info')">
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt class="text-ink-2">{{ t('devices.stateLabel') }}</dt>
          <dd><StateBadge :state="device.state" /></dd>
          <dt class="text-ink-2">{{ t('devices.profile') }}</dt>
          <dd>{{ device.profile }}</dd>
          <dt class="text-ink-2">{{ t('devices.model') }}</dt>
          <dd>{{ device.vendor }} · {{ device.models.join(', ') }}</dd>
          <dt class="text-ink-2">{{ t('devices.transport') }}</dt>
          <dd>{{ device.transport }}{{ device.read ? ` · ${device.read}` : '' }}</dd>
          <dt class="text-ink-2">{{ t('devices.interval') }}</dt>
          <dd>{{ t('devices.seconds', { n: device.interval_s }) }}</dd>
          <template v-if="device.last_poll">
            <dt class="text-ink-2">{{ t('devices.lastPoll') }}</dt>
            <dd>
              <span :style="device.last_poll.ok ? undefined : { color: 'var(--fault)' }">
                {{ pollText(device.last_poll) }}
              </span>
              <span v-if="site.model" class="text-ink-2">
                · {{ formatDateTime(device.last_poll.at, lang, site.model.tz, { timeStyle: 'medium' }) }}
              </span>
            </dd>
          </template>
          <template v-if="device.netting">
            <dt class="text-ink-2">{{ t('devices.netting') }}</dt>
            <dd>{{ device.netting }}</dd>
          </template>
        </dl>
        <p v-if="!device.verified" class="mt-3 flex items-start gap-1.5 text-sm" style="color: var(--notice)">
          <TriangleAlert :size="16" class="mt-0.5 shrink-0" aria-hidden="true" />
          {{ t('devices.unverifiedLong') }}
        </p>
      </Card>
      <DeviceStatus :device="device" class="min-[1024px]:col-span-2" />
    </div>
  </Page>
</template>
