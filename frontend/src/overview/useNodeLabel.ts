import { useI18n } from 'vue-i18n'
import { formatPercent, type Lang } from '@/format'
import { directed, type NodeKind, type RolePower } from './power'

/** Translated node label: "PV · 2 sources", "Grid", "Battery · 64 %", "Wallbox" (never a count of loadpoints or consumers). */
export function useNodeLabel() {
  const { t, locale } = useI18n()
  return (n: RolePower, soc?: number, socApprox = false): string => {
    const name = t(`roles.${n.kind}`)
    if (n.kind === 'pv' && n.count > 1) return t('flow.pvSources', { name, n: n.count })
    if (n.kind !== 'battery' || soc === undefined) return name
    const pct = formatPercent(soc, locale.value as Lang)
    return t('flow.detail', { name, detail: socApprox ? `≈${pct}` : pct })
  }
}

/** "charging", "import" …: the direction of a battery or grid value in words, else ''. */
export function useDirectionText() {
  const { t } = useI18n()
  return (kind: NodeKind, w: number | undefined): string => {
    // Keys spelled out for the i18n key check.
    const text = {
      charging: () => t('flow.charging'),
      discharging: () => t('flow.discharging'),
      import: () => t('flow.import'),
      export: () => t('flow.export'),
    }
    const { dir } = directed(kind, w)
    return dir ? text[dir]() : ''
  }
}
