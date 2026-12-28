import { createPinia } from 'pinia'
import { createApp, watch } from 'vue'
import App from './App.vue'
import { createAppI18n } from './i18n'
import { LiveClient, liveURL } from './live/client'
import { liveKey } from './live/useSubscription'
import { createNotifier, notificationsSupported, showNotification } from './live/notify'
import { unauthorized } from './api/client'
import { createAppRouter, recheckSession } from './router'
import { usePreferencesStore } from './stores/preferences'
import { useSessionStore } from './stores/session'
import { useSiteStore } from './stores/site'
import { lockPageBehindDialog } from './layout/dialogScroll'
import { preventZoom } from './layout/noZoom'
import { registerWorker } from './pwa/update'
import { useVersionStore } from './stores/version'
import './styles/main.css'

const app = createApp(App)
const pinia = createPinia()
app.use(pinia)

const prefs = usePreferencesStore()
const i18n = createAppI18n(prefs.language)
watch(
  () => prefs.language,
  (lang) => {
    i18n.global.locale.value = lang
  },
)

const site = useSiteStore()
const notifier = createNotifier(
  () =>
    prefs.notifications &&
    !document.hasFocus() &&
    notificationsSupported() &&
    Notification.permission === 'granted',
  ({ tag, device, register }) => {
    const body = register ? i18n.global.t('notify.fault', { register }) : i18n.global.t('notify.stale')
    // A refused notification changes nothing: the badge and the devices page show the fault.
    showNotification(device, { body, tag }).catch(() => undefined)
  },
)
const live = new LiveClient({
  url: liveURL(window.location),
  onDeviceState: (device, state) => {
    site.setDeviceState(device, state)
    notifier.deviceState(device, state)
  },
  onStatus: notifier.status,
  onSiteChanged: () => void site.load(),
})

const router = createAppRouter()
app.use(i18n).use(router).provide(liveKey, live)
app.mount('#app')

void site.load()
live.start()

window.addEventListener(unauthorized, () => void recheckSession(router))

// Changes made while the connection was down sent no frame: load the model again.
let connected = false
watch(live.connected, (open) => {
  if (!open) return
  if (connected) void site.load()
  connected = true
})

// A new server version removed the file of a page: load the new UI, at most once a minute.
window.addEventListener('vite:preloadError', () => {
  const key = 'pvmon.reloaded'
  if (Date.now() - Number(sessionStorage.getItem(key)) < 60_000) return
  sessionStorage.setItem(key, String(Date.now()))
  window.location.reload()
})

// Logging in or out changes what may be read (auth.public_read: false): reload the model
// and reconnect the live data at once instead of after their backoff.
const session = useSessionStore()
watch(
  // null until the first answer: the start above already loaded with that session.
  () => (session.ready ? (session.user?.id ?? 0) : null),
  (_, before) => {
    if (before === null) return
    void site.load()
    live.stop()
    live.start()
  },
)
useVersionStore().start()

registerWorker()

// iOS Safari shows :active only on a page that listens to touches.
document.addEventListener('touchstart', () => undefined, { passive: true })
preventZoom(document)
lockPageBehindDialog(document)
