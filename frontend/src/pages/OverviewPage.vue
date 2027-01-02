<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import HealthStrip from '@/health/HealthStrip.vue'
import { RouterLink } from 'vue-router'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import { useLayout } from '@/layout/mode'
import { useSubscription } from '@/live/useSubscription'
import { useOverviewEnergy } from '@/energy/useOverviewEnergy'
import Breakdown from '@/overview/Breakdown.vue'
import EnergyTable from '@/overview/EnergyTable.vue'
import LastDays from '@/overview/LastDays.vue'
import EnergyFlow from '@/overview/EnergyFlow.vue'
import PowerNow from '@/overview/PowerNow.vue'
import TrendChart from '@/overview/TrendChart.vue'
import { balance } from '@/overview/balance'
import { listDays } from '@/overview/trend'
import { useTrend } from '@/overview/useTrend'
import { overviewKeys, powerState, type Lookup, type NodeKind, type RolePower } from '@/overview/power'
import { useNodeLabel } from '@/overview/useNodeLabel'
import { formatPower, type Lang } from '@/format'
import { useSessionStore } from '@/stores/session'
import { useSiteStore } from '@/stores/site'

const { t, locale } = useI18n()
const site = useSiteStore()
const { phone } = useLayout()
const label = useNodeLabel()

/** No meter yet: the first start before the setup wizard (spec 3, 11.14). */
const empty = computed(() => site.model?.meters.length === 0)
const session = useSessionStore()
const model = computed(() => (empty.value ? null : site.model))

const keys = computed(() => (model.value ? overviewKeys(model.value) : []))
const { values } = useSubscription(keys)
const get: Lookup = (key) => {
  const v = values.value[key]?.value
  return typeof v === 'number' ? v : undefined
}
const state = computed(() => (model.value ? powerState(model.value, get) : null))
const total = computed(() =>
  state.value ? formatPower(balance(state.value).from.total, locale.value as Lang) : '',
)

const energy = useOverviewEnergy(model)
const trend = useTrend(model)
const lastDays = computed(() => trend.points.value.slice(-listDays).reverse())
const errorKey = computed(() => energy.error.value ?? trend.error.value)

// Only the kind is kept: the sheet follows the live node, sign and all.
const kind = ref<NodeKind | null>(null)
const anchor = ref<DOMRect | null>(null)
function open(node: RolePower, box?: DOMRect): void {
  anchor.value = box ?? null
  kind.value = node.kind
}
const selected = computed(() => state.value?.nodes.find((n) => n.kind === kind.value) ?? null)
const selectedLabel = computed(() =>
  selected.value && state.value ? label(selected.value, state.value.soc, state.value.socApprox) : '',
)
</script>

<template>
  <Page :title="t('nav.overview')">
    <p v-if="errorKey" class="text-sm text-fault" role="alert">
      {{ t(errorKey) }}
    </p>
    <HealthStrip v-if="!empty" />
    <Card v-if="empty" :title="t('overview.empty.title')">
      <p class="text-sm text-ink-2">{{ t('overview.empty.text') }}</p>
      <RouterLink
        v-if="session.user"
        :to="{ name: 'wizard' }"
        class="mt-3 inline-flex min-h-11 items-center rounded-control bg-accent px-4 text-sm font-medium text-on-accent"
      >
        {{ t('overview.empty.start') }}
      </RouterLink>
      <RouterLink
        v-else
        :to="{ name: 'login', query: { next: '/wizard' } }"
        class="mt-3 inline-block text-sm text-accent underline"
      >
        {{ t('overview.empty.login') }}
      </RouterLink>
    </Card>
    <!-- One column, or in wide windows two rows with the same columns: the flow beside
         today, the trend beside the table. -->
    <div
      v-if="state && model"
      class="grid grid-cols-1 gap-4"
      :class="phone ? '' : 'min-[1280px]:grid-cols-[minmax(0,1.6fr)_minmax(min-content,1fr)]'"
    >
      <template v-if="phone">
        <PowerNow :state="state" @select="open" />
        <EnergyTable :rows="energy.rows.value" phone :value="energy.value" />
        <LastDays :points="lastDays" :keys="trend.keys.value" />
      </template>
      <template v-else>
        <Card class="flex min-w-0 flex-col">
          <h2 class="text-lg font-semibold">{{ t('flow.title') }}</h2>
          <p class="text-sm text-ink-2 tabular-nums">{{ t('power.sum', { value: total }) }}</p>
          <EnergyFlow
            class="mx-auto my-auto max-w-3xl pt-3"
            :state="state"
            :selected="kind"
            @select="open"
          />
        </Card>
        <EnergyTable
          :rows="energy.rows.value"
          :phone="false"
          :value="energy.value"
          :only="['today']"
        />
        <TrendChart :points="trend.points.value" :keys="trend.keys.value" />
        <EnergyTable
          :rows="energy.rows.value"
          :phone="false"
          :value="energy.value"
          :only="['month', 'year', 'total']"
        />
      </template>
      <Breakdown
        :node="selected"
        :label="selectedLabel"
        :site="model"
        :get="get"
        :rows="energy.rows.value"
        :value="energy.value"
        :anchor="anchor"
        @close="kind = null"
      />
    </div>
  </Page>
</template>
