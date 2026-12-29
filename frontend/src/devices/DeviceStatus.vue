<script setup lang="ts">
// Status of one device (spec 11.3 Devices, 12): a history card with the day bars of the
// connection and every status register, and a message card for one range or one day. The
// register buttons show only the chosen ones (stored per device and browser).
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Check, X } from '@lucide/vue'
import { fetchStatus, fetchStatusDays } from '@/api/client'
import { connectionRegister, type DeviceDetail, type StatusEvent, type StatusSpan } from '@/api/types'
import Card from '@/components/Card.vue'
import { readStored, writeStored } from '@/composables/storage'
import { usePolled } from '@/composables/usePolled'
import { formatDateTime, formatLocalDate, type Lang } from '@/format'
import { addDays } from '@/format/localdate'
import { useSiteStore } from '@/stores/site'
import StatusBars from './StatusBars.vue'
import StatusLegend from './StatusLegend.vue'
import { carried, dayBars, levelColor } from './status'
import { statusChoices, useStatusDays } from './useStatusDays'

const props = defineProps<{ device: DeviceDetail }>()
const { t, locale } = useI18n()
const lang = computed(() => locale.value as Lang)
const route = useRoute()
const router = useRouter()
const site = useSiteStore()
const { stored, n, today, days, desktop } = useStatusDays(true)
const day = computed(() => (typeof route.query.day === 'string' ? route.query.day : ''))

/** The message list shows today, a week or everything the bars show. */
type Span = 'today' | 'week' | 'all'
const span = ref<Span>('all')
const spanDays = computed(() => ({ today: 1, week: 7, all: n.value })[span.value])
const from = computed(() =>
  day.value || (today.value ? addDays(today.value, 1 - spanDays.value) : ''),
)
const to = computed(() => day.value || today.value || '')

const refreshMs = 60_000
const bars = usePolled(
  () => (days.value[0] ? { id: props.device.id, start: days.value[0], end: today.value! } : null),
  fetchStatusDays,
  refreshMs,
)
const list = usePolled(
  () => (from.value ? { id: props.device.id, start: from.value, end: to.value } : null),
  fetchStatus,
  refreshMs,
)

/** The registers to show alone, stored per device; none chosen shows all. */
const storageKey = computed(() => `pvmon.device.${props.device.id}.only`)
const only = ref(new Set<string>())
const registers = computed(() => [connectionRegister, ...props.device.status.map((r) => r.name)])
watch(
  storageKey,
  (k) => {
    try {
      only.value = new Set(JSON.parse(readStored(k) ?? '[]') as string[])
    } catch {
      only.value = new Set()
    }
  },
  { immediate: true },
)
// A stored name that the profile no longer has must not hide everything.
const chosen = computed(() => registers.value.filter((r) => only.value.has(r)))
const shown = computed(() => (chosen.value.length ? chosen.value : registers.value))
function choose(next: string[]): void {
  only.value = new Set(next.length === registers.value.length ? [] : next)
  writeStored(storageKey.value, JSON.stringify([...only.value]))
}
const toggle = (name: string) =>
  choose(
    only.value.has(name)
      ? chosen.value.filter((r) => r !== name)
      : [...chosen.value, name],
  )

const label = (name: string) => {
  if (name === connectionRegister) return t('status.connection')
  const l = props.device.status.find((r) => r.name === name)?.label
  return l?.[lang.value] ?? l?.en ?? name
}
/** Text of a state: the connection by its level, else the profile texts. */
function message(register: string, e: Pick<StatusSpan, 'level' | 'texts'> | StatusEvent): string {
  if (register === connectionRegister) {
    if (e.level === 'ok') return t('status.online')
    if (e.level === 'fault') return t('devices.state.stale')
    return e.level === 'offline' ? t('status.level.offline') : t('status.stopped')
  }
  const texts = (e.texts ?? []).map((x) => x[lang.value] ?? x.en ?? '').join(', ')
  return texts || t(`status.level.${e.level}`)
}
const rows = computed(() =>
  shown.value.map((name) => {
    const mine = bars.data.value?.registers.find((r) => r.register === name)
    return {
      name,
      label: label(name),
      last: mine?.last,
      ...dayBars(mine?.days ?? [], days.value, (s) => message(name, s)),
    }
  }),
)

const select = (d: string) =>
  void router.replace({ query: d === day.value ? {} : { day: d }, hash: '#status' })
function pick(s: Span): void {
  span.value = s
  if (day.value) select(day.value)
}
const spans = computed<{ key: Span; text: string }[]>(() => [
  { key: 'today', text: t('day.today') },
  { key: 'week', text: t('status.days', { n: 7 }) },
  { key: 'all', text: t('status.days', { n: n.value }) },
])

const date = (d: string) =>
  formatLocalDate(d, lang.value, { weekday: 'short', day: 'numeric', month: 'short' })
const time = (at: string, since: boolean) =>
  site.model
    ? formatDateTime(at, lang.value, site.model.tz, since ? undefined : { timeStyle: 'short' })
    : at
/** The messages, newest first, under their day. */
const groups = computed(() => {
  const mine = (list.data.value?.events ?? []).filter((e) => shown.value.includes(e.register))
  const inRange = mine
    .filter((e) => e.at.slice(0, 10) >= from.value && e.at.slice(0, 10) <= to.value)
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
  const out: { title: string; since: boolean; events: StatusEvent[] }[] = []
  for (const e of inRange) {
    const title = date(e.at.slice(0, 10))
    if (out.at(-1)?.title !== title) out.push({ title, since: false, events: [] })
    out.at(-1)!.events.push(e)
  }
  // What began earlier explains the colour of a selected day as much as its own changes.
  const before = day.value ? carried(mine, day.value) : []
  if (before.length) out.push({ title: t('status.carried'), since: true, events: before })
  return out
})
const count = computed(() => groups.value.reduce((sum, g) => sum + g.events.length, 0))

/** A flapping register gives thousands of rows: they are rendered in steps. */
const step = 200
const limit = ref(step)
const scroller = ref<HTMLElement | null>(null)
function more(): void {
  limit.value += step
  // The button goes with the last rows: the keyboard position stays in the list.
  if (limit.value >= count.value) scroller.value?.focus({ preventScroll: true })
}
watch([from, to, () => shown.value.join()], () => (limit.value = step))
const visible = computed(() => {
  let left = limit.value
  return groups.value.flatMap((g) => {
    const events = g.events.slice(0, left)
    left -= events.length
    return events.length ? [{ ...g, events }] : []
  })
})
</script>

<template>
  <Card id="status" :title="t('status.historyTitle')" class="scroll-mt-4">
    <p class="-mt-1 mb-3 text-sm text-ink-2">{{ t('status.deviceHint') }}</p>
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <!-- One register needs no choice. -->
      <div
        v-if="registers.length > 1"
        class="flex flex-wrap gap-2"
        role="group"
        :aria-label="t('status.showOnly')"
      >
        <button
          type="button"
          class="min-h-9 rounded-control px-3 text-sm"
          :class="chosen.length ? 'bg-fill' : 'toggle-on'"
          :aria-pressed="!chosen.length"
          @click="choose([])"
        >
          {{ t('status.all') }}
        </button>
        <button
          v-for="r in registers"
          :key="r"
          type="button"
          class="flex min-h-9 items-center gap-1 rounded-control px-3 text-sm"
          :class="only.has(r) ? 'toggle-on' : 'bg-fill'"
          :aria-pressed="only.has(r)"
          @click="toggle(r)"
        >
          <Check v-if="only.has(r)" :size="14" aria-hidden="true" />{{ label(r) }}
        </button>
      </div>
      <div v-if="desktop" class="seg flex" role="group" :aria-label="t('status.range')">
        <button
          v-for="c in statusChoices"
          :key="c"
          type="button"
          class="min-h-9 px-4 text-sm"
          :class="stored === c ? 'toggle-on' : 'text-ink-2'"
          :aria-pressed="stored === c"
          @click="stored = c"
        >
          {{ t('status.days', { n: c }) }}
        </button>
      </div>
    </div>
    <p v-if="bars.error.value" class="mb-2 text-sm text-fault" role="alert">{{ t(bars.error.value) }}</p>
    <ul class="flex flex-col">
      <li
        v-for="r in rows"
        :key="r.name"
        class="flex flex-col gap-2 border-t border-line py-3 lg:flex-row lg:items-center lg:gap-4"
      >
        <div class="flex justify-between gap-x-4 text-sm lg:w-44 lg:shrink-0 lg:flex-col">
          <span class="font-semibold">{{ r.label }}</span>
          <span v-if="r.last" class="flex items-center gap-1.5 text-ink-2">
            <span class="size-2.5 shrink-0 rounded-full" :style="{ background: levelColor(r.last.level) }" aria-hidden="true" />
            {{ message(r.name, r.last) }}
          </span>
        </div>
        <StatusBars
          class="min-w-0 lg:flex-1"
          no-axis
          :levels="r.levels"
          :spans="r.spans"
          :days="days"
          :label="t('status.history', { name: r.label })"
          :selected="day"
          @select="select"
        />
      </li>
    </ul>
    <div v-if="days[0]" class="flex justify-between text-xs text-ink-2 lg:pl-48">
      <span>{{ formatLocalDate(days[0], lang, { day: 'numeric', month: 'short' }) }}</span>
      <span>{{ t('day.today') }}</span>
    </div>
    <div class="mt-3"><StatusLegend /></div>
  </Card>

  <Card>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-lg font-semibold">{{ t('status.messages') }}</h2>
      <div class="seg flex" role="group" :aria-label="t('status.messageRange')">
        <button
          v-for="s in spans"
          :key="s.key"
          type="button"
          class="min-h-9 px-4 text-sm"
          :class="!day && span === s.key ? 'toggle-on' : 'text-ink-2'"
          :aria-pressed="!day && span === s.key"
          @click="pick(s.key)"
        >
          {{ s.text }}
        </button>
      </div>
    </div>
    <div class="my-2 flex min-h-9 flex-wrap items-center gap-2 text-sm">
      <span v-if="list.data.value" class="text-ink-2">{{ t('status.changes', { n: count }) }}</span>
      <button
        v-if="day"
        type="button"
        class="toggle-on flex min-h-9 items-center gap-1.5 rounded-control px-3"
        :title="t('status.clearDay')"
        @click="select(day)"
      >
        {{ date(day) }}<X :size="14" aria-hidden="true" />
        <span class="sr-only">{{ t('status.clearDay') }}</span>
      </button>
    </div>
    <p v-if="list.error.value" class="mb-2 text-sm text-fault" role="alert">{{ t(list.error.value) }}</p>
    <p v-if="list.data.value?.truncated" class="mb-2 text-sm text-ink-2" role="status">
      {{ t('status.truncated') }}
      <!-- A day is the shortest time there is. -->
      <template v-if="!day && span !== 'today'">{{ t('status.shorter') }}</template>
    </p>
    <div
      ref="scroller"
      class="h-80 overflow-y-auto rounded-control border border-line lg:h-96"
      tabindex="0"
      role="region"
      :aria-label="t('status.messages')"
    >
      <!-- A cut list cannot tell that there is nothing: older changes are missing. -->
      <p v-if="list.data.value && !list.data.value.truncated && !count" class="p-3 text-sm text-ink-2">{{ t('status.noneRange') }}</p>
      <section v-for="g in visible" :key="g.title">
        <h3 class="sticky top-0 bg-[color-mix(in_srgb,var(--ink)_4%,var(--card-solid))] px-3 py-1.5 text-xs font-semibold text-ink-2">{{ g.title }}</h3>
        <ul>
          <li
            v-for="e in g.events"
            :key="`${e.register}-${e.at}`"
            class="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-line px-3 py-2 text-sm"
          >
            <span class="tabular-nums text-ink-2" :class="g.since ? 'w-40' : 'w-12'">
              {{ g.since ? t('status.since', { time: time(e.at, true) }) : time(e.at, false) }}
            </span>
            <span class="w-36 font-semibold">{{ label(e.register) }}</span>
            <span class="flex flex-1 items-center gap-1.5">
              <span class="size-2.5 shrink-0 rounded-full" :style="{ background: levelColor(e.level) }" aria-hidden="true" />
              {{ message(e.register, e) }}
            </span>
          </li>
        </ul>
      </section>
      <button
        v-if="count > limit"
        type="button"
        class="min-h-11 w-full border-t border-line text-sm font-semibold"
        @click="more"
      >
        {{ t('status.more') }}
      </button>
    </div>
  </Card>
</template>
