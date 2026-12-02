<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Card from '@/components/Card.vue'
import Page from '@/components/Page.vue'
import { useLayout } from '@/layout/mode'
import { useSubscription } from '@/live/useSubscription'
import { useOverviewEnergy } from '@/energy/useOverviewEnergy'
import Breakdown from '@/overview/Breakdown.vue'
import EnergyTable from '@/overview/EnergyTable.vue'
import KpiTiles from '@/overview/KpiTiles.vue'
import LastDays from '@/overview/LastDays.vue'
import EnergyFlow from '@/overview/EnergyFlow.vue'
import PowerNow from '@/overview/PowerNow.vue'
import TrendChart from '@/overview/TrendChart.vue'
import { listDays } from '@/overview/trend'
import { useTrend } from '@/overview/useTrend'
import { overviewKeys, powerState, type Lookup, type RolePower } from '@/overview/power'
import { useNodeLabel } from '@/overview/useNodeLabel'
import { useSessionStore } from '@/stores/session'
import { useSiteStore } from '@/stores/site'

const { t } = useI18n()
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

const energy = useOverviewEnergy(model)
const today = (name: string) => energy.value(name, 'today')
const trend = useTrend(model)
const lastDays = computed(() => trend.points.value.slice(-listDays).reverse())
const errorKey = computed(() => energy.error.value ?? trend.error.value)

const selected = ref<RolePower | null>(null)
const selectedLabel = computed(() =>
  selected.value && state.value ? label(selected.value, state.value.soc, state.value.socApprox) : '',
)
</script>

<template>
  <Page :title="t('nav.overview')">
    <p v-if="site.error" class="text-sm" style="color: var(--fault)">{{ t(site.error) }}</p>
    <p v-if="errorKey" class="text-sm" style="color: var(--fault)">
      {{ t(errorKey) }}
    </p>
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
    <!-- Phones and narrow windows stack everything; wide ones put the flow over the
         trend, beside the figures over the table. -->
    <div
      v-if="state && model"
      class="grid flex-1 grid-cols-1 gap-3"
      :class="phone ? '' : 'min-[1280px]:grid-cols-[minmax(0,1fr)_minmax(32.5rem,max-content)]'"
    >
      <div class="flex min-w-0 flex-col gap-3">
        <PowerNow v-if="phone" :state="state" @select="selected = $event" />
        <Card v-else :title="t('flow.title')">
          <EnergyFlow class="mx-auto max-w-3xl" :state="state" @select="selected = $event" />
        </Card>
        <TrendChart
          v-if="!phone"
          class="flex-1"
          :points="trend.points.value"
          :keys="trend.keys.value"
        />
      </div>
      <!-- 520 px, wider for large figures, but at most 610 px (30 % above the first width). -->
      <div class="flex max-w-[38rem] min-w-0 flex-col gap-3">
        <KpiTiles :rows="energy.rows.value" :phone="phone" :value="today" />
        <EnergyTable
          class="flex-1"
          :rows="energy.rows.value"
          :phone="phone"
          :value="energy.value"
        />
        <LastDays v-if="phone" :points="lastDays" :keys="trend.keys.value" />
      </div>
      <Breakdown
        :node="selected"
        :label="selectedLabel"
        :site="model"
        :get="get"
        @close="selected = null"
      />
    </div>
  </Page>
</template>
