<script setup lang="ts">
// A setting with common values as buttons and "Custom" for any other one (spec 11.3).
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { sameValue, split, type Unit } from '@/settings/duration'
import SelectField from './select/SelectField.vue'

const props = defineProps<{
  label: string
  presets: { value: string; label: string }[]
  /** Units of a custom duration, smallest first; none for a plain number. */
  units?: Unit[]
  hint?: string
  error?: string
  disabled?: boolean
}>()
const model = defineModel<string>({ required: true })
const { t } = useI18n()
const id = useId()

const preset = computed(() => props.presets.find((p) => sameValue(p.value, model.value)))
const custom = ref(false)
const showCustom = computed(() => custom.value || !preset.value)

const initial = () =>
  props.units ? split(model.value, props.units) : { n: model.value, unit: 's' as Unit }
const n = ref(initial().n)
const unit = ref<Unit>(initial().unit)
const written = () => (n.value === '' ? '' : `${n.value}${props.units ? unit.value : ''}`)
// A value set from outside (loaded, saved) moves into the inputs.
watch(model, (v) => {
  if (v !== written()) ({ n: n.value, unit: unit.value } = initial())
})

// Keys spelled out for the i18n key check.
const unitName = (u: Unit) =>
  ({
    s: t('settings.units.s'),
    m: t('settings.units.m'),
    h: t('settings.units.h'),
    d: t('settings.units.d'),
    y: t('settings.units.y'),
  })[u]
const unitOptions = computed(() =>
  (props.units ?? []).map((u) => ({ value: u, label: unitName(u) })),
)

function pick(value: string): void {
  custom.value = false
  model.value = value
}
function typed(value: string): void {
  n.value = value
  custom.value = true
  model.value = written()
}
function changeUnit(u: Unit): void {
  unit.value = u
  custom.value = true
  model.value = written()
}
</script>

<template>
  <div class="flex flex-col gap-1.5 text-sm">
    <span :id="`${id}-label`" class="font-semibold">{{ label }}</span>
    <span v-if="hint" class="text-xs text-ink-2">{{ hint }}</span>
    <div
      class="flex flex-wrap gap-1 self-start rounded-control bg-well p-1 max-md:self-stretch"
      role="group"
      :aria-labelledby="`${id}-label`"
    >
      <button
        v-for="p in presets"
        :key="p.value"
        type="button"
        class="min-h-10 flex-1 rounded-chip px-3 whitespace-nowrap disabled:opacity-60"
        :class="!showCustom && preset === p ? 'toggle-on' : 'text-ink-2'"
        :aria-pressed="!showCustom && preset === p"
        :disabled="disabled"
        @click="pick(p.value)"
      >
        {{ p.label }}
      </button>
      <button
        type="button"
        class="min-h-10 flex-1 rounded-chip px-3 disabled:opacity-60"
        :class="showCustom ? 'toggle-on' : 'text-ink-2'"
        :aria-pressed="showCustom"
        :disabled="disabled"
        @click="custom = true"
      >
        {{ t('settings.custom') }}
      </button>
    </div>
    <div v-if="showCustom" class="flex items-center gap-2">
      <input
        :value="n"
        type="number"
        min="1"
        inputmode="numeric"
        :aria-label="t('settings.customValue', { name: label })"
        :aria-invalid="error ? 'true' : undefined"
        :disabled="disabled"
        class="min-h-11 w-32 rounded-control border border-line bg-tile px-3 text-base disabled:opacity-60"
        @input="typed(($event.target as HTMLInputElement).value)"
      />
      <SelectField
        v-if="unitOptions.length > 1"
        :model-value="unit"
        :options="unitOptions"
        :label="t('settings.unit', { name: label })"
        @update:model-value="changeUnit"
      />
    </div>
    <p v-if="error" class="text-xs text-fault">{{ error }}</p>
  </div>
</template>
