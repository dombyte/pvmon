<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import { ChevronRight, TriangleAlert } from '@lucide/vue'
import { fetchDevices } from '@/api/client'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import { useLayout } from '@/layout/mode'
import StateBadge from '@/devices/StateBadge.vue'
import { usePollText } from '@/devices/usePollText'

const pollText = usePollText()
const { t } = useI18n()
const router = useRouter()
const { narrow } = useLayout()
const open = (id: string) => void router.push({ name: 'device', params: { id } })
/** Device states change with the health sweep; refresh like the status card. */
const refreshMs = 15_000
const { data, error } = usePolled(true, fetchDevices, refreshMs)
const devices = computed(() => data.value?.devices ?? [])
</script>

<template>
  <Page :title="t('nav.devices')">
    <p v-if="error" class="text-sm" style="color: var(--fault)">{{ t(error) }}</p>
    <!-- A dense table on wide screens, stacked rows when narrow. -->
    <Card v-if="devices.length && !narrow" class="overflow-x-auto">
      <table class="w-full text-left text-sm">
        <thead>
          <tr class="text-xs text-ink-2">
            <th scope="col" class="py-2 pr-3 font-medium">{{ t('devices.info') }}</th>
            <th scope="col" class="px-3 font-medium">{{ t('devices.stateLabel') }}</th>
            <th scope="col" class="px-3 font-medium">{{ t('devices.profile') }}</th>
            <th scope="col" class="px-3 font-medium">{{ t('devices.interval') }}</th>
            <th scope="col" class="px-3 font-medium">{{ t('devices.pollDuration') }}</th>
            <th scope="col" class="pl-3 font-medium">{{ t('devices.metersHead') }}</th>
          </tr>
        </thead>
        <tbody>
          <!-- The whole row opens the device; the link is the keyboard way in. -->
          <tr
            v-for="d in devices"
            :key="d.id"
            class="cursor-pointer border-t border-line hover:bg-well"
            @click="open(d.id)"
          >
            <th scope="row" class="py-2.5 pr-3 font-normal">
              <RouterLink
                :to="{ name: 'device', params: { id: d.id } }"
                class="text-base font-semibold text-accent"
                @click.stop
              >
                {{ d.id }}
              </RouterLink>
              <span class="block text-xs text-ink-2">{{ d.vendor }} · {{ d.models[0] ?? d.profile }}</span>
            </th>
            <td class="px-3 whitespace-nowrap"><StateBadge :state="d.state" /></td>
            <td class="px-3">
              {{ d.profile }}
              <span
                v-if="!d.verified"
                class="flex items-center gap-1.5 text-xs"
                style="color: var(--notice)"
              >
                <TriangleAlert :size="14" class="shrink-0" aria-hidden="true" />
                {{ t('devices.unverified') }}
              </span>
            </td>
            <td class="px-3 whitespace-nowrap">{{ t('devices.every', { n: d.interval_s }) }}</td>
            <td class="px-3 whitespace-nowrap">
              {{ d.last_poll ? pollText(d.last_poll) : '–' }}
            </td>
            <td class="pl-3">{{ d.meters.join(', ') }}</td>
          </tr>
        </tbody>
      </table>
    </Card>
    <Card v-else-if="devices.length">
      <ul class="flex flex-col">
        <li v-for="d in devices" :key="d.id" class="border-t border-line first:border-t-0">
          <RouterLink
            :to="{ name: 'device', params: { id: d.id } }"
            class="row grid items-center gap-x-4 gap-y-1 rounded-control py-3 hover:bg-well"
          >
            <span class="min-w-0">
              <h2 class="truncate text-lg font-semibold">{{ d.id }}</h2>
              <span class="block text-sm break-words text-ink-2">
                {{ d.vendor }} · {{ d.models[0] ?? d.profile }}
              </span>
              <span
                v-if="!d.verified"
                class="flex items-center gap-1.5 text-sm"
                style="color: var(--notice)"
              >
                <TriangleAlert :size="16" class="shrink-0" aria-hidden="true" />
                {{ t('devices.unverified') }}
              </span>
            </span>
            <StateBadge :state="d.state" />
            <span class="info min-w-0 text-sm text-ink-2">
              <span class="block truncate">{{ d.profile }}</span>
              {{ t('devices.every', { n: d.interval_s }) }}<template v-if="d.last_poll">
                · {{ pollText(d.last_poll) }}</template>
            </span>
            <span class="info min-w-0 text-sm text-ink-2">
              {{ t('devices.meters', { list: d.meters.join(', ') }) }}
            </span>
            <ChevronRight :size="18" class="chevron text-ink-2" aria-hidden="true" />
          </RouterLink>
        </li>
      </ul>
    </Card>
  </Page>
</template>

<style scoped>
.row {
  grid-template-columns: minmax(0, 1fr) auto auto;
}
.info {
  grid-column: 1 / -1;
}
.chevron {
  grid-area: 1 / 3;
}
</style>
