<script setup lang="ts">
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { fetchConfig } from '@/api/client'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import { useLayout } from '@/layout/mode'
import AuditCard from '@/settings/AuditCard.vue'
import DevicesSection from '@/settings/DevicesSection.vue'
import GeneralSettings from '@/settings/GeneralSettings.vue'
import TokensCard from '@/settings/TokensCard.vue'
import UsersCard from '@/settings/UsersCard.vue'

// Settings (spec 11.3, admin only) in five areas: beside each other on desktop, a list
// that opens one of them in the compact layout. The area is part of the address.
const { t } = useI18n()
const route = useRoute()
const { mode } = useLayout()
const { data, error, reload } = usePolled(true, fetchConfig, 0)
/** Counts changes made here, so the audit log shows them. */
const changes = ref(0)
function saved(): void {
  changes.value++
  void reload()
}

const ids = ['plant', 'devices', 'access', 'data', 'log'] as const
type Section = (typeof ids)[number]
// Keys spelled out for the i18n key check.
const sections = computed<{ id: Section; title: string; help: string }[]>(() => [
  { id: 'plant', title: t('settings.areas.plant'), help: t('settings.areas.plantHelp') },
  { id: 'devices', title: t('settings.areas.devices'), help: t('settings.areas.devicesHelp') },
  { id: 'access', title: t('settings.areas.access'), help: t('settings.areas.accessHelp') },
  { id: 'data', title: t('settings.areas.data'), help: t('settings.areas.dataHelp') },
  { id: 'log', title: t('settings.areas.log'), help: t('settings.areas.logHelp') },
])
const compact = computed(() => mode.value === 'compact')
/** The area from the address; desktop always shows one. */
const section = computed<Section | null>(() => {
  const asked = ids.find((i) => i === route.query.section)
  return asked ?? (compact.value ? null : 'plant')
})
</script>

<template>
  <Page :title="t('nav.settings')">
    <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
    <RouterLink
      v-if="compact && section"
      :to="{ name: 'settings' }"
      class="flex min-h-11 items-center gap-1 self-start rounded-control border border-line bg-tile px-3 text-sm"
    >
      <ChevronLeft :size="16" aria-hidden="true" />{{ t('settings.areas.label') }}
    </RouterLink>
    <div class="grid items-start gap-3" :class="compact ? '' : 'grid-cols-[240px_minmax(0,1fr)]'">
      <nav
        v-if="!compact || !section"
        :aria-label="t('settings.areas.label')"
        class="glass flex flex-col gap-1 rounded-card p-2"
      >
        <RouterLink
          v-for="s in sections"
          :key="s.id"
          :to="{ name: 'settings', query: { section: s.id } }"
          :aria-current="section === s.id ? 'page' : undefined"
          class="flex min-h-14 items-center gap-2 rounded-control px-3"
          :class="section === s.id ? 'toggle-on' : 'hover:bg-well'"
        >
          <span class="flex min-w-0 flex-1 flex-col">
            <span class="font-semibold">{{ s.title }}</span>
            <span class="text-xs font-normal text-ink-2">{{ s.help }}</span>
          </span>
          <ChevronRight v-if="compact" :size="18" class="text-ink-2" aria-hidden="true" />
        </RouterLink>
      </nav>
      <div v-if="section" class="flex max-w-4xl min-w-0 flex-col gap-3">
        <template v-if="section === 'plant'">
          <GeneralSettings
            v-if="data"
            :title="t('settings.areas.plant')"
            :settings="data.settings"
            :keys="['site.name', 'site.interval', 'status.offline_after', 'auth.public_read']"
            @saved="saved"
          />
        </template>
        <DevicesSection
          v-else-if="section === 'devices'"
          :add="route.query.add === '1'"
          @saved="saved"
        />
        <template v-else-if="section === 'access'">
          <UsersCard @changed="changes++" />
          <TokensCard @changed="changes++" />
        </template>
        <template v-else-if="section === 'data'">
          <GeneralSettings
            v-if="data"
            :title="t('settings.areas.data')"
            :settings="data.settings"
            :keys="['storage.retention', 'storage.backup_interval', 'storage.max_backups']"
            @saved="saved"
          />
        </template>
        <AuditCard v-else :version="changes" />
      </div>
    </div>
  </Page>
</template>
