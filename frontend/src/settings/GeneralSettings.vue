<script setup lang="ts">
import { Lock } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { putSettings } from '@/api/client'
import type { SettingView } from '@/api/types'
import Card from '@/components/Card.vue'
import ChoiceField from '@/components/ChoiceField.vue'
import TextField from '@/components/TextField.vue'
import { useSessionStore } from '@/stores/session'
import type { Unit } from './duration'
import { formError, type FormError } from './errors'
import { changesOf, formOf, settingFields, type SettingForm, type SettingKey } from './settings'

// App settings (spec 3): applied without restart; keys from config.yaml or env are locked.
const props = defineProps<{
  title: string
  settings: Record<string, SettingView>
  /** The settings of this area. */
  keys: SettingKey[]
}>()
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const session = useSessionStore()
const form = ref<SettingForm>(formOf(props.settings))
const busy = ref(false)
const saved = ref(false)
const error = ref<FormError | null>(null)
// By value: every tab focus reloads an equal object, which must not undo an edit.
watch(
  () => JSON.stringify(props.settings),
  () => (form.value = formOf(props.settings)),
)
const shown = computed(() => settingFields.filter((f) => props.keys.includes(f.key)))

// Keys spelled out for the i18n key check.
const labels: Record<SettingKey, () => string> = {
  'site.name': () => t('settings.general.siteName'),
  'site.interval': () => t('settings.general.interval'),
  'status.offline_after': () => t('settings.general.offlineAfter'),
  'auth.public_read': () => t('settings.general.publicRead'),
  'storage.retention': () => t('settings.general.retention'),
  'storage.backup_interval': () => t('settings.general.backupInterval'),
  'storage.max_backups': () => t('settings.general.maxBackups'),
}
const unitText: Record<Unit, (n: number) => string> = {
  s: () => t('settings.units.s'),
  m: () => t('settings.units.m'),
  h: () => t('settings.units.h'),
  d: (n) => t('settings.units.d', n),
  y: (n) => t('settings.units.y', n),
}
/** "15 min" for "15m". */
const option = (v: string) => ({
  value: v,
  label: `${v.slice(0, -1)} ${unitText[v.slice(-1) as Unit](Number(v.slice(0, -1)))}`,
})
/** Common values per setting; "custom" takes any other. */
const choices: Partial<Record<SettingKey, { units?: Unit[]; values: string[] }>> = {
  'site.interval': { units: ['s', 'm'], values: ['1s', '5s', '10s'] },
  'status.offline_after': { units: ['m', 'h'], values: ['5m', '15m', '1h'] },
  'storage.retention': { units: ['d', 'y'], values: ['1y', '5y', '10y'] },
  'storage.backup_interval': { units: ['h', 'd'], values: ['6h', '24h', '7d'] },
  'storage.max_backups': { values: ['3', '7', '14'] },
}
const presets = (k: SettingKey) =>
  (choices[k]?.values ?? []).map((v) =>
    choices[k]?.units ? option(v) : { value: v, label: v },
  )

const locked = (k: SettingKey) => props.settings[k]?.locked === true
const hint = (k: SettingKey) => {
  if (locked(k)) return t('settings.lockedHint')
  return k === 'site.interval' ? t('settings.general.intervalHint') : undefined
}
const text = (k: SettingKey) => ({
  get: () => String(form.value[k]),
  set: (v: string) => (form.value[k] = v),
})

async function save(): Promise<void> {
  const set = changesOf(formOf(props.settings), form.value, props.settings)
  saved.value = false
  error.value = null
  if (Object.keys(set).length === 0) return
  busy.value = true
  try {
    await putSettings(set)
    saved.value = true
    if ('auth.public_read' in set) await session.load()
    emit('saved')
  } catch (err) {
    error.value = formError(err, t)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Card :title="title">
    <form class="flex flex-col gap-5" @submit.prevent="save">
      <template v-for="f in shown" :key="f.key">
        <label v-if="f.kind === 'bool'" class="flex min-h-11 items-center gap-3 text-sm">
          <input
            v-model="form[f.key]"
            type="checkbox"
            class="size-5 accent-accent"
            :disabled="locked(f.key)"
          />
          <span class="flex flex-col">
            <span class="font-semibold">{{ labels[f.key]() }}</span>
            <span class="text-xs text-ink-2">
              {{ locked(f.key) ? t('settings.lockedHint') : t('settings.general.publicReadHint') }}
            </span>
          </span>
          <Lock v-if="locked(f.key)" :size="14" class="text-ink-2" aria-hidden="true" />
        </label>
        <ChoiceField
          v-else-if="choices[f.key]"
          :model-value="text(f.key).get()"
          :label="labels[f.key]()"
          :presets="presets(f.key)"
          :units="choices[f.key]?.units"
          :disabled="locked(f.key)"
          :hint="hint(f.key)"
          :error="error?.fields[f.key]"
          @update:model-value="text(f.key).set"
        />
        <TextField
          v-else
          :model-value="text(f.key).get()"
          :label="labels[f.key]()"
          :disabled="locked(f.key)"
          :hint="hint(f.key)"
          :error="error?.fields[f.key]"
          @update:model-value="text(f.key).set"
        />
      </template>
      <div class="flex flex-wrap items-center gap-3 border-t border-line pt-3">
        <button
          type="submit"
          class="min-h-11 rounded-control bg-accent px-4 font-semibold text-on-accent disabled:opacity-60"
          :disabled="busy"
        >
          {{ t('settings.save') }}
        </button>
        <p v-if="saved" class="text-sm text-ink-2" role="status">{{ t('settings.saved') }}</p>
        <p v-if="error?.key" class="text-sm text-fault" role="alert">{{ t(error.key) }}</p>
      </div>
    </form>
  </Card>
</template>
