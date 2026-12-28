<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { usePreferencesStore, type ThemeChoice } from '@/stores/preferences'

const { t } = useI18n()
const prefs = usePreferencesStore()

const choices: ThemeChoice[] = ['system', 'light', 'dark']
// Keys spelled out for the i18n key check.
const label = (c: ThemeChoice) =>
  ({ system: t('theme.system'), light: t('theme.light'), dark: t('theme.dark') })[c]
</script>

<template>
  <div class="seg flex" role="group" :aria-label="t('theme.label')">
    <button
      v-for="c in choices"
      :key="c"
      type="button"
      class="min-h-10 px-3 text-sm"
      :class="prefs.theme === c ? 'toggle-on' : 'text-ink-2'"
      :aria-pressed="prefs.theme === c"
      @click="prefs.theme = c"
    >
      {{ label(c) }}
    </button>
  </div>
</template>
