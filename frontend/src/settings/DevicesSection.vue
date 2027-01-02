<script setup lang="ts">
// Devices and their meters (spec 11.3, 11.14): one list; a device opens to be edited.
// Changes collect in a draft until they are saved; config.yaml objects are locked.
import { ChevronDown, Download, Lock, Plus } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { downloadConfig, errorKey, fetchConfig, fetchProfiles } from '@/api/client'
import Card from '@/components/Card.vue'
import { saveBlob } from '@/composables/saveBlob'
import { stateColor, useStateText } from '@/devices/state'
import RemoveDevice from '@/settings/RemoveDevice.vue'
import { useSiteStore } from '@/stores/site'
import AddDevice from '@/wizard/AddDevice.vue'
import DeviceEditor from '@/wizard/DeviceEditor.vue'
import { changesOf, deviceAddress, meterName, type DraftObject } from '@/wizard/draft'
import HierarchyStep from '@/wizard/HierarchyStep.vue'
import MetersStep from '@/wizard/MetersStep.vue'
import SaveStep from '@/wizard/SaveStep.vue'
import { createWizard } from '@/wizard/state'

/** `add`: start with a new device (first start, spec 11.14). */
const props = defineProps<{ add?: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const site = useSiteStore()
const route = useRoute()
const router = useRouter()
const w = createWizard()
const loaded = ref(false)
const error = ref<string | null>(null)
const adding = ref(false)
const open = ref<string | null>(null)
const saved = ref(false)

onMounted(async () => {
  try {
    const [cfg, prof] = await Promise.all([fetchConfig(true), fetchProfiles(true)])
    w.reset(cfg.objects, cfg.config_rev)
    w.profiles.value = prof.profiles
    w.siteInterval.value = String(cfg.settings['site.interval']?.value ?? '')
    loaded.value = true
    adding.value = props.add === true
  } catch (err) {
    error.value = errorKey(err)
  }
})

const devices = computed(() => w.draft.value.filter((o) => o.kind === 'device'))
const dirty = computed(() => changesOf(w.orig.value, w.draft.value).length > 0)
const stateOf = (id: string) =>
  site.model?.devices.find((d) => d.id === id)?.state ?? 'unconfigured'
const stateText = useStateText()
const info = (d: DraftObject) =>
  [d.body.profile, deviceAddress(d, w.draft.value)].filter(Boolean).join(' · ')
const unreadable = (d: DraftObject) =>
  w.orig.value.find((o) => o.kind === 'device' && o.id === d.id)?.unreadable ?? []

/** The meters that a removal of the device takes along. */
const metersOf = (id: string) =>
  w.draft.value
    .filter((o) => o.kind === 'meter' && o.body.device === id && !o.locked)
    .map(meterName)

// Leaving drops the draft and a started add flow: ask first.
const flow = useTemplateRef('flow')
/** Whether the open editor holds values that are not in the draft yet. */
const typed = ref(false)
const unsaved = () =>
  dirty.value || typed.value || (adding.value && flow.value?.started === true)
/** Closing or changing the open row drops what was typed there. */
function toggle(id: string): void {
  if (typed.value && !window.confirm(t('wizard.save.leave'))) return
  open.value = open.value === id ? null : id
}
const mayLeave = () => !unsaved() || window.confirm(t('wizard.save.leave'))
onBeforeRouteLeave(mayLeave)
// Another area of the settings unmounts this one too; other query changes do not.
onBeforeRouteUpdate((to, from) => to.query.section === from.query.section || mayLeave())
const warnUnload = (e: BeforeUnloadEvent) => unsaved() && e.preventDefault()
window.addEventListener('beforeunload', warnUnload)
onBeforeUnmount(() => window.removeEventListener('beforeunload', warnUnload))

const pending = useTemplateRef('pending')
const showPending = () => pending.value?.scrollIntoView({ block: 'start' })
const cardEnd = useTemplateRef('cardEnd')
const pendingSeen = ref(false)
const observer = new IntersectionObserver(
  (all) => (pendingSeen.value = all.at(-1)!.intersectionRatio >= 1),
  { threshold: 1 },
)
watch(cardEnd, (el) => {
  observer.disconnect()
  pendingSeen.value = false
  if (el) observer.observe(el)
})
onBeforeUnmount(() => observer.disconnect())

/** Leaves the add flow; the address stops asking for it, so a reload shows the list. */
function leave(): void {
  adding.value = false
  if (route.query.add) void router.replace({ query: { ...route.query, add: undefined } })
}
function done(): void {
  leave()
  saved.value = true
  emit('saved')
}
function start(): void {
  if (typed.value && !window.confirm(t('wizard.save.leave'))) return
  saved.value = false
  open.value = null
  adding.value = true
}
/** The open editor holds a copy of the discarded values, so it closes. */
function discard(): void {
  open.value = null
  w.reset(w.orig.value)
}
async function exportConfig(): Promise<void> {
  error.value = null
  try {
    saveBlob(await downloadConfig(), 'config.yaml')
  } catch (err) {
    error.value = errorKey(err)
  }
}
</script>

<template>
  <div class="flex min-w-0 flex-col gap-3">
    <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
    <template v-if="loaded">
      <p v-if="saved" class="text-sm" role="status">{{ t('wizard.save.done') }}</p>
      <AddDevice v-if="adding" ref="flow" @close="leave" @saved="done" />
      <template v-else>
        <div class="flex flex-wrap items-center gap-2">
          <p class="mr-auto font-semibold">
            {{ t('settings.devices.count', { n: devices.length }, devices.length) }}
          </p>
          <button
            type="button"
            class="flex min-h-11 items-center gap-1.5 rounded-control bg-fill px-3 text-sm"
            @click="exportConfig"
          >
            <Download :size="16" aria-hidden="true" />{{ t('settings.objects.export') }}
          </button>
          <button
            type="button"
            class="flex min-h-11 items-center gap-1.5 rounded-control bg-accent px-3 text-sm font-semibold text-on-accent"
            @click="start"
          >
            <Plus :size="16" aria-hidden="true" />{{ t('wizard.devices.add') }}
          </button>
        </div>
        <Card v-if="!devices.length">
          <p class="text-sm">{{ t('wizard.devices.none') }}</p>
        </Card>
        <section
          v-for="d in devices"
          :key="d.id"
          :aria-label="t('settings.objects.card', { id: d.id })"
          class="glass rounded-card px-4 md:px-5"
        >
          <h2>
            <button
              type="button"
              class="press-flat flex min-h-16 w-full items-center gap-3 py-2 text-left"
              :aria-expanded="open === d.id"
              @click="toggle(d.id)"
            >
              <span
                class="size-2.5 shrink-0 rounded-full"
                :style="{ background: stateColor[stateOf(d.id)] }"
              />
              <span class="flex min-w-0 flex-1 flex-col">
                <span class="font-semibold">{{ d.id }}</span>
                <span class="text-xs break-all text-ink-2">{{ info(d) }}</span>
              </span>
              <span class="text-xs text-ink-2">{{ stateText(stateOf(d.id)) }}</span>
              <span v-if="d.locked" class="flex items-center gap-1 text-xs text-ink-2">
                <Lock :size="12" aria-hidden="true" />
                <span class="max-[479px]:sr-only">{{ t('settings.objects.file') }}</span>
              </span>
              <ChevronDown
                :size="18"
                class="shrink-0 text-ink-2 transition-transform"
                :class="open === d.id ? 'rotate-180' : ''"
                aria-hidden="true"
              />
            </button>
          </h2>
          <div v-if="open === d.id" class="flex flex-col gap-4 border-t border-line py-4">
            <p v-if="unreadable(d).length" class="text-sm text-fault">
              {{ t('settings.objects.unreadable', { paths: unreadable(d).join(', ') }) }}
            </p>
            <p v-if="d.locked" class="rounded-control bg-well p-3 text-sm">
              {{ t('settings.lockedHint') }}
            </p>
            <DeviceEditor
              v-else
              :device="d.id"
              @cancel="open = null"
              @typed="typed = $event"
            />
            <MetersStep :device="d.id" />
            <HierarchyStep :device="d.id" />
            <RemoveDevice
              v-if="!d.locked"
              :device="d.id"
              :meters="metersOf(d.id)"
              @confirm="w.remove(d.id)"
            />
          </div>
        </section>
        <div v-if="dirty" ref="pending">
          <Card :title="t('wizard.save.pending')">
            <SaveStep @saved="done" />
            <p v-if="typed" class="mt-3 text-sm text-fault">{{ t('wizard.save.typed') }}</p>
            <button
              ref="cardEnd"
              type="button"
              class="mt-3 min-h-11 text-sm text-ink-2 underline"
              @click="discard"
            >
              {{ t('wizard.save.discard') }}
            </button>
          </Card>
        </div>
        <!-- The list to save is below a long editor: this stays in sight. -->
        <div
          v-if="dirty && !pendingSeen"
          class="save-bar glass sticky bottom-2 z-10 flex flex-wrap items-center gap-3 rounded-card p-3"
        >
          <p class="mr-auto text-sm font-semibold">{{ t('wizard.save.pending') }}</p>
          <button
            type="button"
            class="min-h-11 rounded-control bg-accent px-4 text-sm font-semibold text-on-accent"
            @click="showPending"
          >
            {{ t('wizard.save.review') }}
          </button>
        </div>
      </template>
    </template>
  </div>
</template>
