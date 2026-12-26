// Browser notifications (spec 11.12): only for faults, only while the app is open but not
// focused. The server sends changes only, so nothing is replayed at connect.
import type { ServerFrame } from './protocol'

export interface Notice {
  /** Replaces an older notification of the same source. */
  tag: string
  device: string
  /** The status register; absent for stale values. */
  register?: string
}

type StatusFrame = Extract<ServerFrame, { type: 'status' }>

/** Tells `show` about each new fault; `wanted` is asked at the time of the fault. */
export function createNotifier(wanted: () => boolean, show: (n: Notice) => void) {
  const active = new Map<string, string>()
  // `fault` identifies the fault of a source, null when it has none: a repeat is silent.
  function see(n: Notice, fault: string | null): void {
    if (fault === null) {
      active.delete(n.tag)
      return
    }
    if (active.get(n.tag) === fault) return
    active.set(n.tag, fault)
    if (wanted()) show(n)
  }
  return {
    status: (f: StatusFrame): void =>
      see(
        { tag: `${f.device}/${f.register}`, device: f.device, register: f.register },
        f.level === 'fault' ? String(f.code) : null,
      ),
    deviceState: (device: string, state: string): void =>
      see({ tag: device, device }, state === 'stale' ? state : null),
  }
}

export function notificationsSupported(): boolean {
  return 'Notification' in window && window.isSecureContext
}

/** Mobile browsers allow notifications only through the service worker. */
export async function showNotification(title: string, options: NotificationOptions): Promise<void> {
  const reg = await navigator.serviceWorker?.getRegistration()
  if (reg?.active) await reg.showNotification(title, options)
  else new Notification(title, options)
}
