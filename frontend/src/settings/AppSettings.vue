<script setup lang="ts">
// Settings area "App" (spec 11.3): what belongs to this browser, open without a login.
import { LogIn, LogOut, RefreshCw, UserRound } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Card from '@/components/Card.vue'
import LanguageSelect from '@/components/LanguageSelect.vue'
import ThemeToggle from '@/components/ThemeToggle.vue'
import { builtVersion, useVersionStore, type CheckResult } from '@/stores/version'
import { notificationsSupported } from '@/live/notify'
import { useLogout } from '@/settings/useLogout'
import { usePreferencesStore } from '@/stores/preferences'
import { useSessionStore } from '@/stores/session'

const { t } = useI18n()
const version = useVersionStore()
const session = useSessionStore()
const logout = useLogout()
const prefs = usePreferencesStore()
const result = ref<CheckResult | null>(null)
const canNotify = notificationsSupported()
// The browser can revoke the permission at any time: the box is only ticked while it holds.
const permission = ref(canNotify ? Notification.permission : 'default')
async function setNotifications(e: Event): Promise<void> {
  const box = e.target as HTMLInputElement
  if (!box.checked) {
    prefs.notifications = false
    return
  }
  const answer = await Notification.requestPermission()
  prefs.notifications = box.checked = answer === 'granted'
  permission.value = answer
}
async function checkNow(): Promise<void> {
  result.value = await version.checkNow()
}
// Keys spelled out for the i18n key check.
const resultText = (r: Exclude<CheckResult, 'available'>) =>
  ({ current: t('update.current'), dev: t('update.dev'), failed: t('update.failed') })[r]
</script>

<template>
  <Card :title="t('settings.areas.app')">
    <div class="flex min-h-13 items-center justify-between gap-3">
      <span>{{ t('settings.app.language') }}</span>
      <LanguageSelect />
    </div>
    <div class="flex min-h-13 items-center justify-between gap-3 border-t border-line">
      <span>{{ t('settings.app.theme') }}</span>
      <span class="flex items-center gap-1 text-ink-2">
        {{ t(`theme.${prefs.theme}`) }}
        <ThemeToggle />
      </span>
    </div>
    <label
      v-if="canNotify"
      class="flex min-h-13 items-center justify-between gap-3 border-t border-line"
    >
      <span>{{ t('settings.app.notifications') }}</span>
      <input
        type="checkbox"
        class="size-5 accent-accent"
        :checked="prefs.notifications && permission === 'granted'"
        @change="setNotifications"
      />
    </label>
    <p v-if="permission === 'denied'" class="pb-2 text-sm text-ink-2" role="status">
      {{ t('settings.app.notificationsBlocked') }}
    </p>
    <div class="flex min-h-13 items-center justify-between gap-3 border-t border-line">
      <span>{{ t('sidebar.version', { version: builtVersion }) }}</span>
      <button
        type="button"
        class="grid size-11 place-items-center rounded-control text-ink-2 hover:bg-well"
        :title="t('update.check')"
        :aria-label="t('update.check')"
        :disabled="version.checking"
        @click="checkNow"
      >
        <RefreshCw :size="18" :class="version.checking ? 'animate-spin' : ''" aria-hidden="true" />
      </button>
    </div>
    <p v-if="result" class="pb-2 text-sm" role="status">
      <button
        v-if="result === 'available'"
        type="button"
        class="min-h-6 font-semibold text-accent underline"
        @click="version.update()"
      >
        {{ t('update.available', { version: version.serverVersion }) }}
      </button>
      <span v-else class="text-ink-2">{{ resultText(result) }}</span>
    </p>
    <div
      v-if="session.ready && !session.setupRequired"
      class="flex min-h-13 items-center justify-between gap-3 border-t border-line"
    >
      <span class="flex min-w-0 items-center gap-2">
        <UserRound :size="16" class="shrink-0 text-ink-2" aria-hidden="true" />
        <span class="break-words">
          {{ session.user ? t('login.as', { name: session.user.name }) : t('settings.app.account') }}
        </span>
      </span>
      <button
        v-if="session.user"
        type="button"
        class="flex min-h-11 items-center gap-1.5 rounded-control px-3 hover:bg-well"
        @click="logout"
      >
        <LogOut :size="16" aria-hidden="true" />
        {{ t('login.logout') }}
      </button>
      <RouterLink
        v-else
        :to="{ name: 'login', query: { next: '/settings' } }"
        class="flex min-h-11 items-center gap-1.5 rounded-control px-3 text-accent hover:bg-well"
      >
        <LogIn :size="16" aria-hidden="true" />
        {{ t('login.title') }}
      </RouterLink>
    </div>
  </Card>
</template>
