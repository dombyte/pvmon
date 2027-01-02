<script setup lang="ts">
// The worst thing that stops the recording right now, above the overview.
import { TriangleAlert } from '@lucide/vue'
import { computed, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { fetchHealth } from '@/api/client'
import { usePolled } from '@/composables/usePolled'
import { useSessionStore } from '@/stores/session'
import { lasting, newMemory, problemsOf, type Problem } from './problems'

const pollMs = 30_000
const { t } = useI18n()
const session = useSessionStore()
const { data, error } = usePolled(true, (_, signal) => fetchHealth(signal), pollMs)
const shown = shallowRef<Problem[]>([])
const memory = newMemory()
watch(data, (report) => {
  if (report) shown.value = lasting(memory, problemsOf(report), Date.now())
})
// Without an answer nothing is known: the offline banner says that.
watch(error, (e) => {
  if (e) shown.value = []
})
const worst = computed(() => shown.value[0])
const text = computed(() => {
  const name = worst.value?.name ?? ''
  const all = {
    device: [t('problems.device.title', { name }), t('problems.device.text')],
    recording: [t('problems.recording.title', { name }), t('problems.recording.text')],
    backup: [t('problems.backup.title'), t('problems.backup.text')],
  }
  return worst.value ? all[worst.value.kind] : []
})
const link = computed(() => {
  if (!session.user || !worst.value) return null
  return worst.value.kind === 'device'
    ? { to: { name: 'devices' }, label: t('problems.openDevices') }
    : { to: { name: 'settings', query: { section: 'syslog' } }, label: t('problems.openLog') }
})
</script>

<template>
  <div v-if="worst" class="glass flex items-center gap-4 rounded-card px-5 py-3" role="alert">
    <TriangleAlert
      :size="20"
      class="shrink-0"
      :class="worst.kind === 'backup' ? 'text-notice' : 'text-fault'"
      aria-hidden="true"
    />
    <div class="min-w-0 flex-1">
      <p class="font-semibold" :class="worst.kind === 'backup' ? 'text-notice' : 'text-fault'">
        {{ text[0] }}
        <span v-if="shown.length > 1" class="font-normal text-ink-2">
          {{ t('problems.more', { n: shown.length - 1 }) }}
        </span>
      </p>
      <p class="text-sm text-ink-2">{{ text[1] }}</p>
    </div>
    <RouterLink
      v-if="link"
      :to="link.to"
      class="flex min-h-11 items-center text-sm font-semibold text-accent"
    >
      {{ link.label }}
    </RouterLink>
  </div>
</template>
