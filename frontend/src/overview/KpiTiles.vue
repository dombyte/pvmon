<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import EnergyCell from '@/energy/EnergyCell.vue'
import { kpiRows, type EnergyRow } from '@/energy/rows'
import type { EnergyValue } from '@/api/types'

const props = defineProps<{
  rows: EnergyRow[]
  phone: boolean
  value: (name: string) => EnergyValue | undefined
}>()
const { t } = useI18n()
const tiles = computed(() => kpiRows(props.rows, props.phone))
/** "PV today"; the one name too long for a desktop tile stands alone. */
const title = (r: EnergyRow) =>
  !props.phone && r.name === 'site/self_consumption'
    ? t(r.labelKey)
    : t('energy.today', { name: t(r.labelKey) })
const color = (r: EnergyRow) => (r.color === 'neutral' ? 'var(--ink-2)' : `var(--${r.color})`)
</script>

<template>
  <div class="grid gap-3" :class="phone ? 'grid-cols-2' : 'grid-cols-3'">
    <div
      v-for="r in tiles"
      :key="r.name"
      class="glass rounded-card"
      :class="phone ? 'p-4' : 'px-3 py-2.5'"
    >
      <p class="flex items-center gap-1.5 text-ink-2" :class="phone ? 'text-[13px]' : 'text-xs'">
        <span class="shrink-0 rounded-full border-2" :class="phone ? 'size-3.5' : 'size-2.5'" :style="{ borderColor: color(r) }" />
        {{ title(r) }}
      </p>
      <p class="mt-1 text-[22px] leading-tight font-semibold md:text-2xl [&_.unit]:text-sm">
        <EnergyCell :value="value(r.name)" :ratio="r.ratio" unit />
      </p>
    </div>
  </div>
</template>
