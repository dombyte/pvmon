<script setup lang="ts">
import { Cable, Globe, Network } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, useTemplateRef, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { probeDevice } from '@/api/client'
import type { ProbeResult } from '@/api/types'
import ChoiceField from '@/components/ChoiceField.vue'
import FieldSelect from './FieldSelect.vue'
import TextField from '@/components/TextField.vue'
import { formError, type FormError } from '@/settings/errors'
import {
  emptyDeviceForm,
  formOf,
  freeID,
  hostPort,
  isValidID,
  objectsOf,
  passwordState,
  probeChanges,
  type DeviceForm,
  type Transport,
} from './draft'
import ProbeView from './ProbeView.vue'
import ProblemList from './ProblemList.vue'
import { useWizard } from './state'

// One device (spec 11.14 step 2): its connection, which the profile limits; "Test" reads
// it once before it goes into the draft. `device` is the ID of a device of the draft to
// edit, empty for a new one with `profile`.
const props = defineProps<{ device?: string; profile?: string }>()
const emit = defineEmits<{ done: [id: string]; cancel: []; typed: [typed: boolean] }>()
const { t } = useI18n()
const w = useWizard()

const editing = computed(() =>
  w.draft.value.find((o) => o.kind === 'device' && o.id === props.device),
)
const form = ref<DeviceForm>(
  editing.value ? formOf(editing.value, w.draft.value) : emptyDeviceForm(),
)
if (props.profile && !editing.value) {
  const name = props.profile.split('/').pop()?.replace(/\.ya?ml$/, '') ?? ''
  form.value.profile = props.profile
  form.value.id = freeID(name, 'device', w.draft.value)
}
/** Built-in profiles speak one protocol; a local file leaves every connection open. */
const protocol = computed(
  () => w.profiles.value.find((p) => p.id === form.value.profile)?.transport,
)
if (protocol.value === 'http') form.value.transport = 'http'
/** Typed but not yet in the draft: leaving or closing the editor would lose it. */
const added = ref(JSON.stringify(form.value))
const typed = computed(() => JSON.stringify(form.value) !== added.value)
watch(typed, (v) => emit('typed', v))
onBeforeUnmount(() => emit('typed', false))
/** A pasted address shows at once as the host and port that will be used. */
const tidy = () => Object.assign(form.value, hostPort(form.value.host, form.value.port))
const result = ref<ProbeResult | null>(null)
const error = ref<FormError | null>(null)
const busy = ref(false)
/** The unit ID being tried by the search, for the status line. */
const trying = ref<number | null>(null)

const cards = computed(() => {
  const all: { value: Transport; label: string; help: string; icon: Component }[] = [
    { value: 'tcp', label: t('wizard.device.tcp'), help: t('wizard.device.tcpHelp'), icon: Network },
    { value: 'rtu', label: t('wizard.device.rtu'), help: t('wizard.device.rtuHelp'), icon: Cable },
    { value: 'http', label: t('wizard.device.http'), help: t('wizard.device.httpHelp'), icon: Globe },
  ]
  const http = protocol.value === 'http'
  return all.filter((c) => !protocol.value || (c.value === 'http') === http)
})
/** Stored connections this device can share, such as one serial bus. */
const connections = computed(() => {
  const list = w.draft.value.filter(
    (o) => o.kind === 'connection' && String(o.body.address).startsWith(`${form.value.transport}://`),
  )
  if (!list.length) return []
  return [
    { value: '', label: t('wizard.device.newConnection') },
    ...list.map((o) => ({ value: o.id, label: `${o.id} · ${String(o.body.address)}` })),
  ]
})
/** The stored connection the form's address matches; picking one fills the address in. */
const connection = computed({
  get: () => {
    const device = objectsOf(form.value, w.draft.value).find((o) => o.kind === 'device')
    const used = String(device?.body.connection ?? '')
    return connections.value.some((c) => c.value === used) ? used : ''
  },
  set: (id: string) => {
    if (!id) {
      // A new connection starts without the address of the one before.
      Object.assign(form.value, { host: '', serial: '', url: 'http://' })
      return
    }
    const body = { connection: id }
    const stored = formOf({ kind: 'device', id: form.value.id, body, locked: false }, w.draft.value)
    const { transport, host, port, serial, speed, parity, stopBits } = stored
    Object.assign(form.value, { transport, host, port, serial, speed, parity, stopBits })
  },
})
const intervals = computed(() => [
  { value: '', label: t('wizard.device.intervalDefault') },
  ...['1s', '10s', '30s'].map((v) => ({ value: v, label: v.replace('s', ' s') })),
])
const parities = [
  { value: 'N', label: 'N' },
  { value: 'E', label: 'E' },
  { value: 'O', label: 'O' },
]
const stopBits = [
  { value: '1', label: '1' },
  { value: '2', label: '2' },
]

const idError = computed(() => {
  const id = form.value.id
  if (!id) return undefined
  if (!isValidID(id)) return t('wizard.device.badID')
  const taken = w.draft.value.some((o) => o.kind === 'device' && o.id === id && id !== props.device)
  return taken ? t('wizard.device.takenID') : undefined
})
const password = computed(() => passwordState(form.value, w.draft.value, w.orig.value))
const missing = computed(() => password.value === 'moved' && !form.value.password)
/** Saving or testing was tried without the password that the new address needs. */
const refused = ref(false)
const passwordText = computed(() => {
  if (password.value === 'moved') return t('wizard.device.passwordMoved')
  return password.value === 'saved' ? t('wizard.device.passwordKeep') : undefined
})

const root = useTemplateRef<HTMLFormElement>('root')
/** Refuses without the password a new address needs; the focus reads out why. */
function refuse(): boolean {
  refused.value = missing.value
  if (refused.value) root.value?.querySelector<HTMLInputElement>('input[type="password"]')?.focus()
  return refused.value
}

const ready = computed(() => form.value.id !== '' && !idError.value && form.value.profile !== '')
const isModbus = computed(() => form.value.transport !== 'http')

async function read(): Promise<ProbeResult | null> {
  error.value = null
  try {
    const objs = objectsOf(form.value, w.draft.value)
    return await probeDevice(probeChanges(objs), form.value.id)
  } catch (err) {
    error.value = formError(err, t)
    return null
  }
}

async function test(): Promise<void> {
  if (refuse()) return
  busy.value = true
  result.value = await read()
  busy.value = false
}

/** Common unit IDs first; stops at the first one that answers. */
const unitCandidates = [1, 2, 3, 4, 5, 10, 100, 247]
async function scan(): Promise<void> {
  busy.value = true
  const before = form.value.unit
  for (const u of unitCandidates) {
    trying.value = u
    form.value.unit = String(u)
    const res = await read()
    if (!res) break
    result.value = res
    if (!res.error) {
      trying.value = null
      busy.value = false
      return
    }
  }
  form.value.unit = before
  trying.value = null
  busy.value = false
}

function apply(): void {
  if (refuse()) return
  w.apply(
    objectsOf(form.value, w.draft.value),
    result.value?.error ? undefined : (result.value ?? undefined),
  )
  added.value = JSON.stringify(form.value)
  emit('done', form.value.id)
}
</script>

<template>
  <form ref="root" class="flex flex-col gap-3" @submit.prevent="apply">
    <div
      class="grid gap-2 min-[640px]:grid-cols-3"
      role="group"
      :aria-label="t('wizard.device.transport')"
    >
      <button
        v-for="c in cards"
        :key="c.value"
        type="button"
        class="press-flat flex items-center gap-3 rounded-card p-3 text-left min-[640px]:flex-col min-[640px]:items-start"
        :class="form.transport === c.value ? 'toggle-on' : 'bg-well'"
        :aria-pressed="form.transport === c.value"
        @click="form.transport = c.value"
      >
        <span
          class="grid size-11 shrink-0 place-items-center rounded-control bg-tile"
          :class="form.transport === c.value ? 'text-accent' : 'text-ink-2'"
        >
          <component :is="c.icon" :size="22" aria-hidden="true" />
        </span>
        <span class="flex flex-col">
          <span class="font-semibold">{{ c.label }}</span>
          <span class="text-xs font-normal text-ink-2">{{ c.help }}</span>
        </span>
      </button>
    </div>
    <div class="grid gap-3 min-[640px]:grid-cols-2">
      <FieldSelect
        v-if="connections.length"
        v-model="connection"
        :options="connections"
        :label="t('wizard.device.existing')"
        class="min-[640px]:col-span-2"
      />
      <template v-if="form.transport === 'tcp'">
        <TextField
          v-model="form.host"
          :label="t('wizard.device.host')"
          required
          @change="tidy"
        />
        <TextField v-model="form.port" type="number" :label="t('wizard.device.port')" />
      </template>
      <template v-else-if="form.transport === 'rtu'">
        <TextField v-model="form.serial" :label="t('wizard.device.serial')" required />
        <TextField v-model="form.speed" type="number" :label="t('wizard.device.speed')" />
        <FieldSelect v-model="form.parity" :options="parities" :label="t('wizard.device.parity')" />
        <FieldSelect
          v-model="form.stopBits"
          :options="stopBits"
          :label="t('wizard.device.stopBits')"
        />
      </template>
      <template v-else>
        <TextField
          v-model="form.url"
          :label="t('wizard.device.url')"
          required
          class="min-[640px]:col-span-2"
        />
        <TextField v-model="form.user" :label="t('wizard.device.user')" autocomplete="off" />
        <TextField
          v-model="form.password"
          type="password"
          :label="password === 'none' ? t('wizard.device.password') : t('wizard.device.passwordSaved')"
          :hint="passwordText"
          :error="refused && missing ? passwordText : undefined"
          autocomplete="new-password"
        />
      </template>
      <TextField
        v-if="isModbus"
        v-model="form.unit"
        type="number"
        :label="t('wizard.device.unit')"
      />
      <TextField
        v-model="form.id"
        :label="t('wizard.device.id')"
        :disabled="!!editing"
        :error="idError"
        :hint="t('wizard.device.idHint')"
        required
      />
      <TextField
        v-if="editing"
        v-model="form.profile"
        :label="t('wizard.device.profile')"
        required
      />
    </div>
    <ChoiceField
      v-model="form.interval"
      :label="t('wizard.device.interval')"
      :hint="
        form.interval
          ? t('wizard.device.intervalOwn')
          : t('wizard.device.intervalSite', { value: w.siteInterval.value })
      "
      :presets="intervals"
      :units="['s', 'm']"
    />
    <div class="flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="min-h-11 rounded-control bg-fill px-3 text-sm disabled:opacity-60"
        :disabled="!ready || busy"
        @click="test"
      >
        {{ t('wizard.probe.test') }}
      </button>
      <button
        v-if="isModbus"
        type="button"
        class="min-h-11 rounded-control bg-fill px-3 text-sm disabled:opacity-60"
        :disabled="!ready || busy"
        @click="scan"
      >
        {{ t('wizard.probe.scan') }}
      </button>
      <button
        type="submit"
        class="min-h-11 rounded-control bg-accent px-4 text-sm font-medium text-on-accent disabled:opacity-60"
        :disabled="!ready || busy"
      >
        {{ editing ? t('wizard.device.update') : t('wizard.next') }}
      </button>
      <button type="button" class="min-h-11 px-3 text-sm text-ink-2" @click="emit('cancel')">
        {{ editing ? t('wizard.cancel') : t('wizard.back') }}
      </button>
      <p v-if="busy" class="text-sm text-ink-2" role="status">
        {{
          trying !== null ? t('wizard.probe.trying', { unit: trying }) : t('wizard.probe.reading')
        }}
      </p>
    </div>
    <ProblemList v-if="error" :error="error" />
    <ProbeView v-if="result" :result="result" />
  </form>
</template>
