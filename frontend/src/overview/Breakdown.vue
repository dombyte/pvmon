<script setup lang="ts">
// The details of a flow node (spec 11.5): a popover at the node in the desktop flow, a
// bottom sheet on phones.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarDays, ChevronRight } from '@lucide/vue'
import type { EnergyValue, SiteModel } from '@/api/types'
import Sheet from '@/components/Sheet.vue'
import EnergyCell from '@/energy/EnergyCell.vue'
import { numberOf, type EnergyRow } from '@/energy/rows'
import type { Column } from '@/energy/useOverviewEnergy'
import { formatPercent, formatPower, type Lang } from '@/format'
import { useLayout } from '@/layout/mode'
import { popoverStyle } from './popover'
import { directed, meterLabel, type Lookup, type NodeKind, type RolePower } from './power'
import { roleColor } from './roles'
import { useDirectionText } from './useNodeLabel'

const props = defineProps<{
  node: RolePower | null
  label: string
  site: SiteModel
  get: Lookup
  rows: EnergyRow[]
  value: (name: string, c: Column) => EnergyValue | undefined
  /** The box of the clicked node; without it the dialog is centred (a sheet on phones). */
  anchor?: DOMRect | null
}>()
const emit = defineEmits<{ close: [] }>()
const { t, locale } = useI18n()
const { phone } = useLayout()
const direction = useDirectionText()
const dialog = ref<InstanceType<typeof Sheet> | null>(null)

const close = () => dialog.value?.close()
// A popover would stay where its node was: a resize closes it.
function closed(): void {
  window.removeEventListener('resize', close)
  emit('close')
}
onBeforeUnmount(() => window.removeEventListener('resize', close))
watch(
  () => props.node?.kind,
  (kind) => {
    if (!kind) return close()
    if (!phone.value) window.addEventListener('resize', close)
    dialog.value?.show()
  },
  // After the patch: the dialog must open with its place already set, else it flashes.
  { flush: 'post' },
)
const place = computed(() =>
  !phone.value && props.anchor && props.node
    ? popoverStyle(props.anchor, props.node.kind, { w: window.innerWidth, h: window.innerHeight })
    : undefined,
)

const fmt = (w: number | undefined) =>
  formatPower(directed(props.node?.kind ?? 'pv', w).power, locale.value as Lang)
const rows = computed(() =>
  (props.node?.meters ?? []).map((id) => ({
    id,
    device: props.site.meters.find((m) => m.id === id)?.device ?? '',
    label: meterLabel(props.site, id, {
      backup: t('roles.backup'),
      ofWhich: (name) => t('flow.ofWhich', { name }),
    }),
    power: props.get(`${id}/power`),
  })),
)
/** How the meters share the node: only with two or more that carry power. */
const shares = computed(() => {
  const parts = rows.value.filter((r) => r.power)
  return props.node?.kind !== 'house' && parts.length > 1 ? parts : []
})

const series: Record<NodeKind, string[]> = {
  pv: ['site/pv', 'site/self_consumption'],
  grid: ['site/grid_in', 'site/grid_out'],
  battery: ['site/battery_in', 'site/battery_out'],
  // Without loadpoints there is no house row: the consumption is the house.
  house: ['site/house_rest', 'site/consumption'],
  wallbox: ['site/loadpoints/wallbox'],
  heatpump: ['site/loadpoints/heatpump'],
  heater: ['site/loadpoints/heater'],
  other: ['site/loadpoints/other'],
}
const today = computed(() => {
  const kind = props.node?.kind
  if (!kind) return []
  const found = series[kind].flatMap((name) => props.rows.filter((r) => r.name === name))
  return kind === 'house' ? found.slice(0, 1) : found
})
/** A consumer's part of today's consumption. */
const ofConsumption = computed(() => {
  const name = today.value[0]?.name
  if (!name || !(name.startsWith('site/loadpoints/') || name === 'site/house_rest')) return null
  const part = numberOf(props.value(name, 'today'))
  const all = numberOf(props.value('site/consumption', 'today'))
  return part === null || !all ? null : formatPercent((part / all) * 100, locale.value as Lang)
})
</script>

<template>
  <Sheet
    ref="dialog"
    :label="label"
    :bottom="phone"
    :class="phone ? '' : anchor ? 'anchored' : 'm-auto w-80'"
    :style="place"
    @close="closed"
  >
    <template v-if="node">
      <dl>
        <dt class="sr-only">{{ t('flow.total') }}</dt>
        <dd class="flex items-baseline gap-2 tabular-nums">
          <span class="text-ink-2 empty:hidden">{{ direction(node.kind, node.power) }}</span>
          {{ ' ' }}
          <span class="text-3xl font-semibold">{{ fmt(node.power) }}</span>
        </dd>
      </dl>
      <div
        v-if="shares.length"
        class="flex h-3 gap-0.5 overflow-hidden rounded-chip"
        aria-hidden="true"
      >
        <span
          v-for="(r, i) in shares"
          :key="r.id"
          :style="{
            flexGrow: Math.abs(r.power ?? 0),
            background: roleColor[node.kind],
            opacity: 1 - (i % 3) * 0.3,
          }"
        />
      </div>
      <ul v-if="rows.length" class="flex flex-col">
        <li v-for="r in rows" :key="r.id" class="border-t border-line">
          <RouterLink
            :to="{ name: 'device', params: { id: r.device } }"
            class="press-flat flex min-h-11 items-center justify-between gap-2 rounded-control text-sm
              hover:bg-well"
          >
            <span class="truncate text-ink-2">{{ r.label }}</span>
            <span class="flex shrink-0 items-center gap-1 tabular-nums">
              {{ direction(node.kind, r.power) }} {{ fmt(r.power) }}
              <ChevronRight :size="16" class="text-ink-2" aria-hidden="true" />
            </span>
          </RouterLink>
        </li>
      </ul>
      <div v-if="today.length" class="text-sm">
        <h3 class="pb-1 text-xs font-semibold text-ink-2">{{ t('energy.colToday') }}</h3>
        <dl>
          <div v-for="r in today" :key="r.name" class="flex justify-between gap-2 py-0.5">
            <dt class="text-ink-2">{{ t(r.labelKey) }}</dt>
            <dd><EnergyCell :value="value(r.name, 'today')" :ratio="r.ratio" unit /></dd>
          </div>
          <div v-if="ofConsumption" class="flex justify-between gap-2 py-0.5">
            <dt class="text-ink-2">{{ t('flow.ofConsumption') }}</dt>
            <dd class="tabular-nums">{{ ofConsumption }}</dd>
          </div>
        </dl>
      </div>
      <RouterLink
        to="/day"
        class="press-flat flex min-h-11 items-center justify-center gap-2 rounded-control bg-fill text-sm
          font-semibold hover:bg-well"
      >
        <CalendarDays :size="16" aria-hidden="true" />{{ t('flow.openDay') }}
      </RouterLink>
    </template>
  </Sheet>
</template>
