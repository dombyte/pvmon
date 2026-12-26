import { useI18n } from 'vue-i18n'
import { formatPercent, type Lang } from '@/format'
import type { RolePower } from './power'

/** Translated node label: "PV · 2 sources", "Grid · import", "Battery · 64 %", "Wallbox" (never a count of loadpoints or consumers). */
export function useNodeLabel() {
  const { t, locale } = useI18n()
  return (n: RolePower, soc?: number, socApprox = false): string => {
    const name = t(`roles.${n.kind}`)
    const p = n.power ?? 0
    switch (n.kind) {
      case 'pv':
        return n.count > 1 ? t('flow.pvSources', { name, n: n.count }) : name
      case 'grid':
        if (p > 0) return t('flow.detail', { name, detail: t('flow.import') })
        if (p < 0) return t('flow.detail', { name, detail: t('flow.export') })
        return name
      case 'battery': {
        const pct = soc === undefined ? '' : formatPercent(soc, locale.value as Lang)
        const level = pct && t('flow.detail', { name, detail: socApprox ? `≈${pct}` : pct })
        // In words: without motion the edge dots do not show the direction.
        if (p === 0) return level || name
        const detail = t(p > 0 ? 'flow.discharging' : 'flow.charging')
        return t('flow.detail', { name: level || name, detail })
      }
      default:
        return name
    }
  }
}
