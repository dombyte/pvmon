<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown } from '@lucide/vue'
import SegmentBar from '@/components/SegmentBar.vue'
import Card from '@/components/Card.vue'
import Tick from '@/components/Tick.vue'
import { readStored, writeStored } from '@/composables/storage'
import { formatPercent, formatPower, type Lang } from '@/format'
import BatteryLevel from './BatteryLevel.vue'
import { balance, capacity, type Item, type Row } from './balance'
import type { PowerState, RolePower } from './power'
import { roleColor, roleIcon } from './roles'
import { useNodeLabel } from './useNodeLabel'

const props = defineProps<{ state: PowerState }>()
const emit = defineEmits<{ select: [node: RolePower] }>()
const { t, locale } = useI18n()
const label = useNodeLabel()
const rows = computed(() => balance(props.state))
const room = computed(() => capacity(props.state))
const battery = computed(() => props.state.nodes.find((n) => n.kind === 'battery'))
const socText = computed(
  () => `${props.state.socApprox ? '≈' : ''}${formatPercent(props.state.soc, locale.value as Lang)}`,
)
const fmt = (w: number | undefined) => formatPower(w, locale.value as Lang)
// The widest value a legend entry shows: the reserved room never runs short.
const widest = computed(() => fmt(99_900))
type Section = { key: 'from' | 'to'; title: string; row: Row }
const sections = computed<Section[]>(() => [
  { key: 'from', title: t('power.from'), row: rows.value.from },
  { key: 'to', title: t('power.to'), row: rows.value.to },
])
/** Grid and battery show their bare name here: the row already says the direction. */
const name = (i: Item) =>
  i.kind === 'battery' || i.kind === 'grid' ? t(`roles.${i.kind}`) : label(i)

const segments = (row: Row) =>
  row.segments.map((seg) => {
    const i = row.items.find((x) => x.kind === seg.kind)
    return {
      key: seg.kind,
      share: seg.share,
      color: roleColor[seg.kind],
      icon: roleIcon[seg.kind],
      label: i ? `${name(i)} ${fmt(i.power)}` : '',
    }
  })
function open(row: Row, kind: string): void {
  const i = row.items.find((x) => x.kind === kind)
  if (i) emit('select', i as RolePower)
}

// Bars only (values folded away), remembered per browser. Only the title button folds.
const storeKey = 'pvmon.power.bars'
const barsOnly = ref(readStored(storeKey) === '1')
function toggle(): void {
  barsOnly.value = !barsOnly.value
  writeStored(storeKey, barsOnly.value ? '1' : '0')
}
</script>

<template>
  <Card>
    <div class="flex items-start justify-between gap-3">
      <h2 class="text-lg font-bold">
        <button
          type="button"
          class="flex min-h-8 items-center gap-1.5"
          :aria-expanded="!barsOnly"
          :aria-label="barsOnly ? t('power.expand') : t('power.collapse')"
          @click="toggle"
        >
          {{ t('power.title') }}
          <ChevronDown
            :size="16"
            class="chevron text-ink-2"
            :class="{ folded: barsOnly }"
            aria-hidden="true"
          />
        </button>
      </h2>
      <button
        v-if="battery"
        type="button"
        class="flex min-h-9 items-center gap-1.5 text-base font-semibold tabular-nums"
        :aria-label="t('power.socChip', { value: socText })"
        @click="emit('select', battery)"
      >
        <BatteryLevel :soc="state.soc" />
        {{ socText }}
      </button>
    </div>
    <!-- One total for both rows: what comes in goes out. -->
    <p class="mb-2 text-sm text-ink-2 tabular-nums">
      <Tick :text="t('power.sum', { value: fmt(rows.from.total) })" />
    </p>
    <div
      v-for="s in sections"
      :key="s.key"
      class="section"
      :class="barsOnly ? 'mb-3 last:mb-0' : 'mb-4 last:mb-0'"
    >
      <h3 class="mb-1.5 text-sm text-ink-2">{{ s.title }}</h3>
      <!-- Each segment opens its breakdown, like its entry in the list. -->
      <SegmentBar :segments="segments(s.row)" @select="open(s.row, $event)" />
      <div class="fold" :class="{ folded: barsOnly }">
        <div class="min-h-0 overflow-hidden">
          <!-- The visible legend over an invisible one holding every entry this row can
               ever show: the card keeps its height when the battery or grid turns around. -->
          <div class="legend mt-1.5">
            <ul class="grid grid-cols-3 content-start gap-x-2 gap-y-1">
              <li v-for="i in s.row.items" :key="i.kind" class="min-w-0">
                <button
                  type="button"
                  class="press-flat flex min-h-9 w-full min-w-0 flex-col text-left"
                  @click="emit('select', i as RolePower)"
                >
                  <span class="flex w-full min-w-0 items-center gap-1 text-xs text-ink-2">
                    <component
                      :is="roleIcon[i.kind]"
                      :size="14"
                      class="shrink-0"
                      :style="{ color: roleColor[i.kind] }"
                      aria-hidden="true"
                    />
                    <span class="truncate">{{ name(i) }}</span>
                  </span>
                  <span class="pl-4.5 text-base font-semibold tabular-nums">
                    <Tick :text="fmt(i.power)" />
                  </span>
                </button>
              </li>
            </ul>
            <ul class="invisible grid grid-cols-3 content-start gap-x-2 gap-y-1" aria-hidden="true">
              <li v-for="i in room[s.key]" :key="i.kind" class="flex min-h-9 min-w-0 flex-col">
                <span class="truncate text-xs">{{ name(i) }}</span>
                <span class="text-base font-semibold">{{ widest }}</span>
              </li>
            </ul>
          </div>
        </div>
      </div>
    </div>
  </Card>
</template>

<style scoped>
/* Both legends in one grid cell: the cell is as tall as the taller one. */
.legend {
  display: grid;
}
.legend > * {
  grid-area: 1 / 1;
}

/* Folding values away: rows collapse smoothly to zero height. */
.fold {
  display: grid;
  grid-template-rows: 1fr;
  transition:
    grid-template-rows 0.25s ease,
    opacity 0.2s ease,
    visibility 0.25s;
}
/* Hidden once folded, so the values leave the accessibility tree too. */
.fold.folded {
  grid-template-rows: 0fr;
  opacity: 0;
  visibility: hidden;
}
.chevron {
  transition: transform 0.25s ease;
}
.chevron.folded {
  transform: rotate(-90deg);
}
</style>
