<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Card from '@/components/Card.vue'
import EnergyCell from '@/energy/EnergyCell.vue'
import Marker from '@/energy/Marker.vue'
import { missingDays, numberOf, type EnergyRow } from '@/energy/rows'
import { formatDayList, type Lang } from '@/format'
import { columns, type Column } from '@/energy/useOverviewEnergy'
import type { EnergyValue } from '@/api/types'

const props = defineProps<{
  rows: EnergyRow[]
  phone: boolean
  value: (name: string, c: Column) => EnergyValue | undefined
  /** Desktop columns; the single column "today" is the list beside the flow. */
  only?: Column[]
}>()
const { t, locale } = useI18n()
const tab = ref<Column>('today')
const wanted = computed(() => props.only ?? columns)
const shown = computed(() => (props.phone ? [tab.value] : wanted.value))
const list = computed(() => !props.phone && wanted.value.length === 1)
const heads = computed<Record<Column, string>>(() => ({
  today: t('energy.colToday'),
  month: t('energy.colMonth'),
  year: t('energy.colYear'),
  total: t('energy.colTotal'),
}))
// Spelled out below the table: the cell tooltip is out of reach on touch screens.
const missing = computed(() =>
  missingDays(props.rows.flatMap((r) => shown.value.map((c) => props.value(r.name, c)))),
)
/** Share of a ratio row of the list; no bar without a value. */
const share = (r: EnergyRow) => (list.value && r.ratio ? numberOf(props.value(r.name, 'today')) : null)
const meterColor = (name: string) =>
  name.endsWith('self_consumption') ? 'var(--pv)' : 'var(--battery)'
// Loadpoints are named by category only; how many there are is the flow's business.
const label = (r: EnergyRow) =>
  r.removed ? t('energy.removedMeter', { name: t(r.labelKey) }) : t(r.labelKey)
</script>

<template>
  <div class="flex flex-col gap-4">
    <div v-if="phone" class="seg grid grid-cols-4" role="tablist">
      <button
        v-for="c in columns"
        :key="c"
        type="button"
        role="tab"
        :aria-selected="tab === c"
        class="min-h-11 text-sm"
        :class="tab === c ? 'toggle-on' : 'text-ink-2'"
        @click="tab = c"
      >
        {{ heads[c] }}
      </button>
    </div>
    <Card :title="phone ? undefined : list ? heads.today : t('energy.title')" class="flex flex-1 flex-col">
      <table class="w-full whitespace-nowrap" :class="phone ? 'text-sm' : 'text-[13px]'">
        <thead v-if="!phone" :class="list ? 'sr-only' : ''">
          <tr class="border-b border-line text-ink-2">
            <th scope="col" class="py-2 text-left font-normal">{{ t('energy.colSeries') }}</th>
            <th v-for="c in shown" :key="c" scope="col" class="py-2 pl-3 text-right font-normal">
              {{ heads[c] }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.name" class="border-b border-line last:border-0">
            <th scope="row" class="text-left font-normal" :class="phone ? 'py-2.5' : 'py-2'">
              <span class="flex items-center gap-2">
                <Marker v-if="!r.ratio" :token="r.color" :series="r.name" />
                {{ label(r) }}
              </span>
              <span
                v-if="share(r) !== null"
                class="mt-1.5 block h-1 overflow-hidden rounded-full bg-fill"
                aria-hidden="true"
              >
                <span
                  class="block h-full rounded-full"
                  :style="{ width: `${share(r)}%`, background: meterColor(r.name) }"
                />
              </span>
            </th>
            <td
              v-for="c in shown"
              :key="c"
              class="pl-3 text-right"
              :class="[phone ? 'py-2.5' : 'py-2', list ? 'text-base font-semibold' : '']"
            >
              <EnergyCell :value="value(r.name, c)" :ratio="r.ratio" :unit="phone || list" />
            </td>
          </tr>
        </tbody>
      </table>
      <p v-if="!list" class="mt-2 text-xs text-ink-2">{{ t('energy.footnote') }}</p>
      <p v-if="missing.length" class="mt-1 text-xs text-ink-2">
        * {{ t('energy.incomplete', { days: formatDayList(missing, locale as Lang) }) }}
      </p>
    </Card>
  </div>
</template>
