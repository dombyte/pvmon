<script setup lang="ts">
// Removing a device asks first and says what happens to the history (spec 11.14).
import { nextTick, ref, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'

defineProps<{ device: string; meters: string[] }>()
const emit = defineEmits<{ confirm: [] }>()
const { t } = useI18n()
const asking = ref(false)
const trigger = useTemplateRef('trigger')
const keep = useTemplateRef('keep')

// The focus starts on the safe choice and goes back where it was.
async function ask(open: boolean): Promise<void> {
  asking.value = open
  await nextTick()
  ;(open ? keep.value : trigger.value)?.focus()
}
</script>

<template>
  <button
    v-if="!asking"
    ref="trigger"
    type="button"
    class="min-h-11 self-start rounded-control px-3 text-sm font-medium text-ink-2 hover:bg-well"
    @click="ask(true)"
  >
    {{ t('settings.devices.remove') }}
  </button>
  <div v-else role="group" :aria-label="t('settings.devices.confirmRemove', { name: device })">
    <p class="font-semibold">{{ t('settings.devices.confirmRemove', { name: device }) }}</p>
    <ul v-if="meters.length" class="mt-2 list-disc pl-5 text-sm text-ink-2">
      <li>{{ t('settings.devices.removeStops', { meters: meters.join(', ') }) }}</li>
      <li>{{ t('settings.devices.removeKeeps') }}</li>
      <li>{{ t('settings.devices.removeHides') }}</li>
    </ul>
    <div class="mt-3 flex justify-end gap-2">
      <button
        ref="keep"
        type="button"
        class="min-h-11 rounded-control bg-fill px-4 text-sm"
        @click="ask(false)"
      >
        {{ t('wizard.cancel') }}
      </button>
      <button
        type="button"
        class="min-h-11 rounded-control bg-fault px-4 text-sm font-semibold text-on-accent"
        @click="emit('confirm')"
      >
        {{ t('settings.devices.removeNamed', { name: device }) }}
      </button>
    </div>
  </div>
</template>
