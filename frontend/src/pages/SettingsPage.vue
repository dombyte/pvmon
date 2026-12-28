<script setup lang="ts">
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { fetchConfig } from '@/api/client'
import Page from '@/components/Page.vue'
import { usePolled } from '@/composables/usePolled'
import { useLayout } from '@/layout/mode'
import { useSessionStore } from '@/stores/session'
import AppSettings from '@/settings/AppSettings.vue'
import AuditCard from '@/settings/AuditCard.vue'
import BackupCard from '@/settings/BackupCard.vue'
import DevicesSection from '@/settings/DevicesSection.vue'
import GeneralSettings from '@/settings/GeneralSettings.vue'
import LogCard from '@/settings/LogCard.vue'
import TokensCard from '@/settings/TokensCard.vue'
import UsersCard from '@/settings/UsersCard.vue'

// Settings (spec 11.3): the open area "App" and six admin areas, in one row above their cards,
// in the compact layout a list that opens one of them. The area is in the address.
const { t } = useI18n()
const route = useRoute()
const { mode } = useLayout()
const session = useSessionStore()
const admin = computed(() => session.user !== null)
// Without a login the server refuses the configuration: do not ask for it.
const { data, error, reload } = usePolled(() => (admin.value ? true : null), fetchConfig, 0)
/** Counts changes made here, so the audit log shows them. */
const changes = ref(0)
function saved(): void {
  changes.value++
  void reload()
}

type Section = 'app' | 'plant' | 'devices' | 'access' | 'data' | 'syslog' | 'log'
// Keys spelled out for the i18n key check.
const all = computed<{ id: Section; title: string; help: string }[]>(() => [
  { id: 'app', title: t('settings.areas.app'), help: t('settings.areas.appHelp') },
  { id: 'plant', title: t('settings.areas.plant'), help: t('settings.areas.plantHelp') },
  { id: 'devices', title: t('settings.areas.devices'), help: t('settings.areas.devicesHelp') },
  { id: 'access', title: t('settings.areas.access'), help: t('settings.areas.accessHelp') },
  { id: 'data', title: t('settings.areas.data'), help: t('settings.areas.dataHelp') },
  { id: 'syslog', title: t('settings.areas.syslog'), help: t('settings.areas.syslogHelp') },
  { id: 'log', title: t('settings.areas.log'), help: t('settings.areas.logHelp') },
])
const sections = computed(() => all.value.filter((s) => admin.value || s.id === 'app'))
const compact = computed(() => mode.value === 'compact')
/** Without a login there is one area: no list of areas. */
const single = computed(() => sections.value.length === 1)
/** The area from the address; the wide layouts always show one. */
const section = computed<Section | null>(() => {
  const asked = sections.value.find((s) => s.id === route.query.section)?.id
  if (asked) return asked
  if (single.value) return 'app'
  if (compact.value) return null
  return admin.value ? 'plant' : 'app'
})
const paired = computed(() => ['app', 'access', 'data'].includes(section.value ?? ''))
</script>

<template>
  <Page :title="t('nav.settings')">
    <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
    <RouterLink
      v-if="compact && section && !single"
      :to="{ name: 'settings' }"
      class="flex min-h-11 items-center gap-1 self-start rounded-full bg-fill px-3 text-sm"
    >
      <ChevronLeft :size="16" aria-hidden="true" />{{ t('settings.areas.label') }}
    </RouterLink>
    <nav
      v-if="!single && !compact"
      :aria-label="t('settings.areas.label')"
      class="seg wraps flex flex-wrap self-start"
    >
      <RouterLink
        v-for="s in sections"
        :key="s.id"
        :to="{ name: 'settings', query: { section: s.id } }"
        :aria-current="section === s.id ? 'page' : undefined"
        class="flex min-h-10 items-center rounded-full px-4 text-sm"
        :class="section === s.id ? 'toggle-on' : 'text-ink-2'"
      >
        {{ s.title }}
      </RouterLink>
    </nav>
    <nav
      v-if="!single && compact && !section"
      :aria-label="t('settings.areas.label')"
      class="glass flex flex-col gap-1 rounded-card p-2"
    >
      <RouterLink
        v-for="s in sections"
        :key="s.id"
        :to="{ name: 'settings', query: { section: s.id } }"
        class="press-flat flex min-h-14 items-center gap-2 rounded-control px-3 hover:bg-well"
      >
        <span class="flex min-w-0 flex-1 flex-col">
          <span class="font-semibold">{{ s.title }}</span>
          <span class="text-xs text-ink-2">{{ s.help }}</span>
        </span>
        <ChevronRight :size="18" class="text-ink-2" aria-hidden="true" />
      </RouterLink>
    </nav>
    <!-- Two cards of an area stand beside each other; one alone takes the width. -->
    <div
      v-if="section"
      class="grid min-w-0 grid-cols-1 gap-3"
      :class="paired ? 'min-[1024px]:grid-cols-2' : ''"
    >
      <AppSettings v-if="section === 'app'" />
      <template v-else-if="section === 'plant'">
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
        <BackupCard />
      </template>
      <LogCard v-else-if="section === 'syslog'" />
      <AuditCard v-else :version="changes" />
    </div>
  </Page>
</template>
