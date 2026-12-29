<script setup lang="ts">
// The first card of a device (spec 11.3 Devices): one panel per kind of meter on desktop,
// one row per meter in the compact layout. Voltage, current and other values are behind
// "Details"; channels without a value are listed apart.
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight, TriangleAlert } from '@lucide/vue'
import type { DeviceDetail } from '@/api/types'
import Card from '@/components/Card.vue'
import { formatPercent, type Lang } from '@/format'
import { useSubscription } from '@/live/useSubscription'
import { directed } from '@/overview/power'
import { roleColor, roleIcon } from '@/overview/roles'
import { useDirectionText } from '@/overview/useNodeLabel'
import { useSiteStore } from '@/stores/site'
import { useRoleLabel } from '@/wizard/roles'
import { formatChannel } from './channel'
import { channelTable } from './channels'
import { meterGroups, type MeterView } from './meters'
import { useChannelName } from './useChannelName'

const props = defineProps<{ device: DeviceDetail }>()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const site = useSiteStore()
const name = useChannelName()
const roleLabel = useRoleLabel()
const direction = useDirectionText()

const keys = computed(() => props.device.blocks.flatMap((b) => b.channels.map((c) => c.key)))
const { values, connected } = useSubscription(keys)
const table = computed(() =>
  channelTable(props.device.blocks, (k) => values.value[k]?.value !== undefined),
)
/** A consumer is shown as its category (wallbox, heat pump). */
const groups = computed(() =>
  meterGroups(
    table.value,
    (b) => site.model?.meters.find((m) => m.id === b.meter)?.category ?? b.role,
  ),
)
const details = computed(() => groups.value.some((g) => g.meters.some((m) => m.details.length)))
const open = ref(false)

// Kinds that no flow node has borrow the icon and colour of a near one.
const near = { backup: 'house', phase: 'grid', consumer: 'other', inverter: 'other' } as const
const lookOf = (kind: string) => {
  const k = (near[kind as keyof typeof near] ?? kind) as keyof typeof roleIcon
  return { icon: roleIcon[k] ?? roleIcon.other, color: roleColor[k] ?? roleColor.other }
}

type Channel = NonNullable<MeterView['power']>
function text(c: Channel): string {
  const v = values.value[c.key]
  return formatChannel(v?.value, v?.unit ?? c.unit, lang.value)
}
// The charger states of the built-in profiles; another value shows as it is. Keys spelled out
// for the i18n key check.
const states = computed<Partial<Record<string, string>>>(() => ({
  not_connected: t('devices.chargerState.not_connected'),
  idle: t('devices.chargerState.idle'),
  waiting: t('devices.chargerState.waiting'),
  ready: t('devices.chargerState.ready'),
  charging: t('devices.chargerState.charging'),
  complete: t('devices.chargerState.complete'),
  error: t('devices.chargerState.error'),
}))
function stateText(m: MeterView): string {
  const v = m.state && values.value[m.state.key]?.value
  return v === undefined ? '' : (states.value[v] ?? String(v))
}
/** Battery and grid power read like in the device list: a direction and no sign. */
function power(m: MeterView): { direction: string; value: string } {
  const c = m.power
  if (!c) return { direction: stateText(m), value: '' }
  const raw = values.value[c.key]?.value
  const role = m.block.role
  if ((role !== 'grid' && role !== 'battery') || typeof raw !== 'number') {
    return { direction: stateText(m), value: text(c) }
  }
  const v = values.value[c.key]?.unit ?? c.unit
  return {
    direction: direction(role, raw),
    value: formatChannel(directed(role, raw).power, v, lang.value),
  }
}
function energy(m: MeterView): string {
  return m.energy
    .map((c) => {
      const v = text(c)
      if (c.name === 'energy_in') return t('devices.energyIn', { v })
      return m.block.role === 'pv' ? t('devices.produced', { v }) : t('devices.energyOut', { v })
    })
    .join(' · ')
}
/** Volts and amperes say what they are; other values need their name. */
const other = (m: MeterView) =>
  m.details
    .map((c) => (c.name === 'voltage' || c.name === 'current' ? text(c) : `${name(c.name)} ${text(c)}`))
    .join(' · ')
const charge = (m: MeterView) => {
  const raw = m.soc && values.value[m.soc.key]?.value
  return typeof raw === 'number' ? raw : undefined
}

/** How pvmon reads the device: one line under its values. */
const facts = computed(() => {
  const d = props.device
  return [
    `${t('devices.profile')}: ${d.profile}`,
    `${t('devices.transport')}: ${d.transport}${d.read ? ` · ${d.read}` : ''}`,
    `${t('devices.interval')}: ${t('devices.every', { n: d.interval_s })}`,
    ...(d.netting ? [`${t('devices.netting')}: ${d.netting}`] : []),
  ].join(' · ')
})
</script>

<template>
  <Card class="min-w-0">
    <p v-if="!connected && Object.keys(values).length" class="mb-2 text-sm text-ink-2" role="status">
      {{ t('devices.disconnected') }}
    </p>
    <h2 class="sr-only">{{ t('devices.channels') }}</h2>
    <div
      class="divide-y divide-line lg:grid lg:grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] lg:gap-2.5 lg:divide-y-0"
      :class="connected ? '' : 'text-ink-2'"
    >
      <section
        v-for="g in groups"
        :key="g.kind"
        class="divide-y divide-line lg:rounded-control lg:border lg:border-line lg:px-3.5 lg:py-3"
      >
        <div class="hidden items-center gap-2.5 pb-1 lg:flex lg:border-b-0!">
          <span
            class="tint grid size-8 place-items-center rounded-full"
            :style="{ color: lookOf(g.kind).color }"
          >
            <component :is="lookOf(g.kind).icon" :size="18" aria-hidden="true" />
          </span>
          <p class="text-sm font-semibold text-ink-2">{{ roleLabel(g.kind) }}</p>
        </div>
        <div v-for="m in g.meters" :key="m.block.meter" class="flex gap-2.5 py-2.5 lg:py-2">
          <span
            class="tint grid size-8 shrink-0 place-items-center rounded-full lg:hidden"
            :style="{ color: lookOf(g.kind).color }"
          >
            <component :is="lookOf(g.kind).icon" :size="18" aria-hidden="true" />
          </span>
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-baseline justify-between gap-x-3">
              <h3 class="font-semibold break-words">
                {{ m.block.label }}<span class="sr-only">, {{ roleLabel(g.kind) }}</span>
              </h3>
              <p v-if="m.power || m.state" class="ml-auto whitespace-nowrap">
                <span v-if="power(m).direction" class="mr-1 text-xs text-ink-2">{{ power(m).direction }}</span>
                <strong class="text-lg lg:text-xl">{{ power(m).value }}</strong>
              </p>
            </div>
            <div v-if="m.soc" class="mt-1 flex items-center gap-2">
              <!-- An unknown charge draws no bar: an empty one would read as 0 %. -->
              <span
                v-if="charge(m) !== undefined"
                class="h-2 flex-1 overflow-hidden rounded-full bg-fill"
                aria-hidden="true"
              >
                <span class="block h-full rounded-full bg-battery" :style="{ width: `${charge(m)}%` }" />
              </span>
              <span class="text-sm font-semibold">
                <span class="sr-only">{{ name('soc') }} </span>
                {{ charge(m) === undefined ? text(m.soc) : formatPercent(charge(m)!, lang) }}
              </span>
            </div>
            <p v-if="m.energy.length" class="text-xs text-ink-2">{{ energy(m) }}</p>
            <p v-if="open && m.details.length" class="mt-1 text-xs text-ink-2">{{ other(m) }}</p>
          </div>
        </div>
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
    <div class="mt-3 flex items-center justify-between gap-3 border-t border-line pt-3">
      <p class="min-w-0 text-xs break-words text-ink-2">{{ facts }}</p>
      <button
        v-if="details"
        type="button"
        class="min-h-11 shrink-0 rounded-control bg-fill px-3 text-sm"
        :aria-expanded="open"
        @click="open = !open"
      >
        {{ open ? t('devices.hideDetails') : t('devices.details') }}
      </button>
    </div>
    <p v-if="!device.verified" class="mt-2 flex items-start gap-1.5 text-sm" style="color: var(--notice)">
      <TriangleAlert :size="16" class="mt-0.5 shrink-0" aria-hidden="true" />
      {{ t('devices.unverifiedLong') }}
    </p>
  </Card>
</template>
