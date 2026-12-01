// Data quality as the header shows it (spec 11.6): shares of the expected 15-minute slots.
import type { QualityResponse, QualitySeries } from '@/api/types'

export type Level = 'excellent' | 'good' | 'patchy' | 'poor'

/** Lowest percentage of each level, best first; below the last one it is poor. */
const levels: [number, Level][] = [
  [95, 'excellent'],
  [80, 'good'],
  [60, 'patchy'],
]
const hundred = 100
const barCount = 5

export interface Quality {
  /** Measured and estimated share together; null while no slot is expected. */
  percent: number | null
  measured: number
  estimated: number
  missing: number
  level: Level | null
  /** Series with missing slots, most first. */
  gaps: QualitySeries[]
  /** Series with estimated slots, most first. */
  estimates: QualitySeries[]
  series: number
  slots: number
}

/** Quality facts only one page knows, such as the missing days of a report. */
export interface QualityNote {
  title: string
  rows: { name: string; value: string }[]
}

export function levelOf(percent: number): Level {
  return levels.find(([min]) => percent >= min)?.[1] ?? 'poor'
}

// Rounded down: only complete data shows as 100 %.
const share = (n: number, of: number) => Math.floor((hundred * n) / of)

export function summarize(r: QualityResponse): Quality {
  const expected = r.slots * r.series.length
  const total = (k: 'measured' | 'estimated') => r.series.reduce((sum, s) => sum + s[k], 0)
  const percent = expected ? share(total('measured') + total('estimated'), expected) : null
  const estimated = expected ? Math.min(percent ?? 0, share(total('estimated'), expected)) : 0
  const worst = (k: 'missing' | 'estimated') =>
    r.series.filter((s) => s[k] > 0).sort((a, b) => b[k] - a[k])
  return {
    percent,
    estimated,
    measured: (percent ?? 0) - estimated,
    missing: percent === null ? 0 : hundred - percent,
    level: percent === null ? null : levelOf(percent),
    gaps: worst('missing'),
    estimates: worst('estimated'),
    series: r.series.length,
    slots: r.slots,
  }
}

/** How full each of the rising bars of the icon is (0–100). */
export function barFill(percent: number | null): number[] {
  const step = hundred / barCount
  return Array.from({ length: barCount }, (_, i) =>
    Math.max(0, Math.min(hundred, (((percent ?? 0) - i * step) / step) * hundred)),
  )
}
