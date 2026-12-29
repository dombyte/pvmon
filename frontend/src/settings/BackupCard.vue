<script setup lang="ts">
// The database download (spec 11.3): the server makes a verified copy and asks for the
// password again.
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Download } from '@lucide/vue'
import { downloadBackup, errorKey } from '@/api/client'
import Card from '@/components/Card.vue'
import Sheet from '@/components/Sheet.vue'
import TextField from '@/components/TextField.vue'
import { saveBlob } from '@/composables/saveBlob'
import { useLayout } from '@/layout/mode'

const { t } = useI18n()
const { mode } = useLayout()
const phone = computed(() => mode.value === 'compact')
const dialog = ref<InstanceType<typeof Sheet> | null>(null)
const password = ref('')
const busy = ref(false)
const error = ref<string | null>(null)
const plain = location.protocol === 'http:'
// The dialog can be closed while the copy is made: the card then tells how it ended.
const open = ref(false)
const saved = ref('')
const failed = ref<string | null>(null)

function show(): void {
  open.value = true
  saved.value = ''
  failed.value = null
  dialog.value?.show()
}
function closed(): void {
  open.value = false
  password.value = ''
  error.value = null
}
// shortcut: the browser holds the whole file in memory; stream to disk (a form post) if
// databases reach some hundred MB.
async function download(): Promise<void> {
  busy.value = true
  error.value = null
  try {
    const file = await downloadBackup(password.value)
    saveBlob(file.blob, file.name)
    saved.value = file.name
    dialog.value?.close()
  } catch (err) {
    if (open.value) error.value = errorKey(err)
    else failed.value = errorKey(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Card :title="t('settings.backup.title')">
    <div class="flex flex-col items-start gap-3">
      <p class="text-sm text-ink-2">{{ t('settings.backup.about') }}</p>
      <button
        type="button"
        class="flex min-h-11 items-center gap-2 rounded-control bg-fill px-4 text-sm font-semibold"
        @click="show"
      >
        <Download :size="16" aria-hidden="true" />{{ t('settings.backup.open') }}
      </button>
      <p v-if="busy && !open" class="text-sm text-ink-2" role="status">
        {{ t('settings.backup.busy') }}
      </p>
      <p v-if="saved" class="text-sm text-ink-2" role="status">
        {{ t('settings.backup.saved', { name: saved }) }}
      </p>
      <p v-if="failed" class="text-sm text-fault" role="alert">
        {{ t('settings.backup.failed', { error: t(failed) }) }}
      </p>
    </div>
    <Sheet
      ref="dialog"
      :label="t('settings.backup.title')"
      :bottom="phone"
      :class="phone ? '' : 'm-auto w-[min(28rem,calc(100vw-2rem))]'"
      @close="closed"
    >
      <p class="text-sm">{{ t('settings.backup.content') }}</p>
      <p class="text-sm text-ink-2">{{ t('settings.backup.key') }}</p>
      <p v-if="plain" class="text-sm" style="color: var(--notice)">{{ t('settings.backup.plain') }}</p>
      <form class="flex flex-col gap-3" @submit.prevent="download">
        <TextField
          v-model="password"
          type="password"
          autocomplete="current-password"
          :label="t('settings.backup.password')"
          required
        />
        <p v-if="error" class="text-sm text-fault" role="alert">{{ t(error) }}</p>
        <button
          type="submit"
          class="min-h-11 rounded-control bg-accent px-4 font-semibold text-on-accent
            disabled:opacity-60"
          :disabled="busy"
        >
          {{ busy ? t('settings.backup.busy') : t('settings.backup.download') }}
        </button>
      </form>
    </Sheet>
  </Card>
</template>
