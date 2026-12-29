<script setup lang="ts">
// Adding a device in four steps (spec 11.14): profile, connection, meters, check. The
// last one saves the draft as one revision; more devices can join it first, which the
// first start needs when the grid meter is a device of its own.
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import CheckStep from './CheckStep.vue'
import DeviceEditor from './DeviceEditor.vue'
import HierarchyStep from './HierarchyStep.vue'
import MetersStep from './MetersStep.vue'
import ProfileStep from './ProfileStep.vue'
import { localFile } from './profiles'
import SaveStep from './SaveStep.vue'
import { useWizard } from './state'

const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()
const w = useWizard()
const step = ref(0)
const choice = ref('')
const path = ref('')
/** Unsaved edits of the device list stay when this flow is left. */
const before = w.draft.value
/** The ID of the device being added, once it is in the draft. */
const device = ref('')

const profile = computed(() => (choice.value === localFile ? path.value.trim() : choice.value))
// Keys spelled out for the i18n key check.
const steps = computed(() => [
  t('wizard.add.profile'),
  t('wizard.add.connection'),
  t('wizard.add.meters'),
  t('wizard.add.check'),
])

defineExpose({ started: computed(() => step.value > 0) })

/** Another profile is another device: the one in the draft goes. */
function toConnection(): void {
  const added = w.draft.value.find((o) => o.kind === 'device' && o.id === device.value)
  if (added && added.body.profile !== profile.value) {
    w.remove(device.value)
    device.value = ''
  }
  step.value = 1
}
function added(id: string): void {
  device.value = id
  step.value = 2
}
function another(): void {
  device.value = ''
  choice.value = ''
  step.value = 0
}
/** Leaving drops what this flow added. */
function cancel(): void {
  w.draft.value = before
  emit('close')
}
</script>

<template>
  <section class="glass flex flex-col gap-4 rounded-card p-4 md:p-5">
    <div class="flex items-center justify-between gap-2">
      <h2 class="text-lg font-semibold">{{ t('wizard.devices.add') }}</h2>
      <button
        type="button"
        class="min-h-11 rounded-control bg-fill px-4 text-sm"
        @click="cancel"
      >
        {{ t('wizard.cancel') }}
      </button>
    </div>
    <ol class="flex gap-2" :aria-label="t('wizard.steps.label')">
      <li
        v-for="(s, i) in steps"
        :key="s"
        class="min-w-0 flex-auto border-t-4 pt-2 text-xs md:text-sm"
        :class="i <= step ? 'border-accent' : 'border-line text-ink-2'"
        :aria-current="i === step ? 'step' : undefined"
      >
        <span class="block break-words" :class="i === step ? 'font-semibold' : ''">
          <span class="block md:inline">{{ i + 1 }}.</span> {{ s }}
        </span>
      </li>
    </ol>
    <template v-if="step === 0">
      <ProfileStep v-model="choice" v-model:path="path" />
      <button
        type="button"
        class="min-h-11 self-end rounded-control bg-accent px-5 text-sm font-semibold text-on-accent disabled:opacity-60"
        :disabled="!profile"
        @click="toConnection"
      >
        {{ t('wizard.next') }}
      </button>
    </template>
    <DeviceEditor
      v-else-if="step === 1"
      :device="device || undefined"
      :profile="profile"
      @done="added"
      @cancel="step = 0"
    />
    <template v-else-if="step === 2">
      <MetersStep :device="device" />
      <HierarchyStep :device="device" />
    </template>
    <template v-else>
      <CheckStep />
      <SaveStep @saved="emit('saved')" />
      <button
        type="button"
        class="min-h-11 self-start rounded-control bg-fill px-4 text-sm"
        @click="another"
      >
        {{ t('wizard.add.another') }}
      </button>
    </template>
    <div v-if="step > 1" class="flex justify-between gap-2 border-t border-line pt-3">
      <button
        type="button"
        class="min-h-11 rounded-control bg-fill px-4 text-sm"
        @click="step--"
      >
        {{ t('wizard.back') }}
      </button>
      <button
        v-if="step === 2"
        type="button"
        class="min-h-11 rounded-control bg-accent px-5 text-sm font-semibold text-on-accent"
        @click="step = 3"
      >
        {{ t('wizard.next') }}
      </button>
    </div>
  </section>
</template>
