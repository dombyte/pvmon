<script setup lang="ts">
// Step 1 of adding a device (spec 11.14): the profile, which decides the connections.
import { Check, ChevronDown } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import TextField from '@/components/TextField.vue'
import { localFile, matching, profileName } from './profiles'
import { useWizard } from './state'

/** A built-in profile ID, `localFile` for an own file, '' while nothing is chosen. */
const choice = defineModel<string>({ required: true })
const path = defineModel<string>('path', { required: true })
const { t } = useI18n()
const w = useWizard()
const open = ref(!choice.value)
const query = ref('')
const found = computed(() => matching(w.profiles.value, query.value))
const chosen = computed(() => {
  if (choice.value === localFile) return t('wizard.device.localFile')
  const p = w.profiles.value.find((x) => x.id === choice.value)
  return p ? profileName(p) : t('wizard.device.chooseProfile')
})

function pick(id: string): void {
  choice.value = id
  open.value = false
  query.value = ''
}
</script>

<template>
  <div class="flex flex-col gap-3">
    <button
      type="button"
      class="flex min-h-14 items-center justify-between gap-2 rounded-control border border-line bg-tile px-4 text-left"
      :aria-expanded="open"
      :aria-label="`${t('wizard.device.profile')}: ${chosen}`"
      @click="open = !open"
    >
      <span class="flex min-w-0 flex-col">
        <span class="font-semibold">{{ chosen }}</span>
        <span v-if="choice && choice !== localFile" class="text-xs text-ink-2">{{ choice }}</span>
      </span>
      <ChevronDown :size="18" class="shrink-0 text-ink-2" aria-hidden="true" />
    </button>
    <div v-if="open" class="flex flex-col gap-1 rounded-control border border-line p-2">
      <input
        v-model="query"
        type="search"
        :aria-label="t('wizard.add.search')"
        :placeholder="t('wizard.add.search')"
        class="min-h-11 rounded-control border border-line bg-tile px-3 text-base"
      />
      <ul class="flex max-h-72 flex-col overflow-y-auto" tabindex="-1">
        <li v-for="p in found" :key="p.id">
          <button
            type="button"
            class="flex min-h-12 w-full items-center gap-2 rounded-chip px-3 text-left hover:bg-well"
            :class="p.id === choice ? 'toggle-on' : ''"
            @click="pick(p.id)"
          >
            <span class="flex min-w-0 flex-1 flex-col">
              <span class="font-medium">{{ profileName(p) }}</span>
              <span class="text-xs text-ink-2">
                {{ p.id }}<template v-if="!p.verified"> · {{ t('devices.unverified') }}</template>
              </span>
            </span>
            <span class="text-xs text-ink-2">{{ p.transport === 'http' ? 'HTTP' : 'Modbus' }}</span>
            <Check v-if="p.id === choice" :size="16" aria-hidden="true" />
          </button>
        </li>
        <li v-if="!found.length" class="px-3 py-2 text-sm text-ink-2">
          {{ t('wizard.add.noProfile') }}
        </li>
        <li class="border-t border-line">
          <button
            type="button"
            class="min-h-11 w-full rounded-chip px-3 text-left text-sm hover:bg-well"
            @click="pick(localFile)"
          >
            {{ t('wizard.device.localFile') }}
          </button>
        </li>
      </ul>
    </div>
    <TextField
      v-if="choice === localFile"
      v-model="path"
      :label="t('wizard.device.profilePath')"
      :hint="t('wizard.device.profilePathHint')"
    />
  </div>
</template>
