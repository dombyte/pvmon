// How a device state looks and reads, the same on every page.
import { useI18n } from 'vue-i18n'
import type { DeviceState } from '@/api/types'

export const stateColor: Record<DeviceState, string> = {
  online: 'var(--battery)',
  stale: 'var(--notice)',
  // Grey, not red: an inverter is away every night.
  offline: 'var(--ink-2)',
  unconfigured: 'var(--ink-2)',
}

export function useStateText() {
  const { t } = useI18n()
  // Keys spelled out for the i18n key check.
  const texts: Record<DeviceState, () => string> = {
    online: () => t('devices.state.online'),
    stale: () => t('devices.state.stale'),
    offline: () => t('devices.state.offline'),
    unconfigured: () => t('devices.state.unconfigured'),
  }
  return (state: DeviceState): string => texts[state]()
}
