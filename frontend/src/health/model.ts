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
  /** One entry per meter, the least complete first. */
  meters: MeterQuality[]
  slots: number
}

/** The slots of a meter that are missing or estimated: its worst counter. */
export interface MeterQuality {
  meter: string
  missing: number
  estimated: number
}

/** Quality facts only one page knows, such as the missing days of a report. */
export interface QualityNote {
  title: string
  rows: { name: string; value: string }[]
}

const slotMs = 900_000
const dayMs = 86_400_000
/** From two days on, a time span is told in days. */
const daysFrom = 2 * dayMs

/** The time a number of slots covers: milliseconds, or days once it is long. */
export function slotSpan(slots: number): { ms: number } | { days: number } {
  const ms = slots * slotMs
  return ms < daysFrom ? { ms } : { days: Math.round((ms / dayMs) * 10) / 10 }
}

export function levelOf(percent: number): Level {
  return levels.find(([min]) => percent >= min)?.[1] ?? 'poor'
}

// Rounded down: only complete data shows as 100 %.
const share = (n: number, of: number) => Math.floor((hundred * n) / of)

function metersOf(series: QualitySeries[]): MeterQuality[] {
  const meters = new Map<string, MeterQuality>()
  for (const { meter, missing, estimated } of series) {
    const m = meters.get(meter) ?? { meter, missing: 0, estimated: 0 }
    m.missing = Math.max(m.missing, missing)
    m.estimated = Math.max(m.estimated, estimated)
    meters.set(meter, m)
  }
  return [...meters.values()].sort((a, b) => b.missing - a.missing || b.estimated - a.estimated)
}

export function summarize(r: QualityResponse): Quality {
  const expected = r.slots * r.series.length
  const total = (k: 'measured' | 'estimated') => r.series.reduce((sum, s) => sum + s[k], 0)
  const percent = expected ? share(total('measured') + total('estimated'), expected) : null
  const estimated = expected ? Math.min(percent ?? 0, share(total('estimated'), expected)) : 0
  return {
    percent,
    estimated,
    measured: (percent ?? 0) - estimated,
    missing: percent === null ? 0 : hundred - percent,
    level: percent === null ? null : levelOf(percent),
    meters: metersOf(r.series),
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
