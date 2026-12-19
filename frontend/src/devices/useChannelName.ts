import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { channelLabel } from './channels'

/** The translated name of a profile channel, for device pages and the probe. */
export function useChannelName(): (name: string) => string {
  const { t } = useI18n()
  // Keys spelled out for the i18n key check.
  const known = computed<Partial<Record<string, string>>>(() => ({
    power: t('devices.channel.power'),
    energy_in: t('devices.channel.energy_in'),
    energy_out: t('devices.channel.energy_out'),
    session_energy: t('devices.channel.session_energy'),
    soc: t('devices.channel.soc'),
    voltage: t('devices.channel.voltage'),
    current: t('devices.channel.current'),
    allowed_current: t('devices.channel.allowed_current'),
    frequency: t('devices.channel.frequency'),
    pf: t('devices.channel.pf'),
    state: t('devices.channel.state'),
  }))
  return (name) => channelLabel(name, (k) => known.value[k] ?? null)
}
