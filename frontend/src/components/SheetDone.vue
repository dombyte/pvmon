<script setup lang="ts">
// The full-width button that closes a phone sheet.
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
</script>

<template>
  <button type="button" class="press-flat min-h-11 w-full shrink-0 rounded-control bg-fill text-sm font-semibold">
    {{ t('common.done') }}
  </button>
</template>
