// Status history (spec 11.3 Status, 12): the day bars the server computed and the changes
// of the message list. Pure; "at" is server time, so its date part is the local day.
import type { StatusDay, StatusEvent, StatusLevel, StatusSpan } from '@/api/types'
import { addDays, type LocalDate } from '@/format/localdate'

/** A level since a time. */
export interface LevelAt {
  at: string
  level: StatusLevel
}

/** CSS colour of a level; null (nothing known) uses the line colour like "none". */
export function levelColor(l: StatusLevel | null): string {
  switch (l) {
    case 'ok':
      return 'var(--battery)'
    case 'notice':
      return 'var(--notice)'
    case 'fault':
      return 'var(--fault)'
    case 'offline':
      return 'var(--ink-2)'
    default:
      return 'var(--line)'
  }
}

/**
 * The fill of a day bar or legend mark. Warning and fault also differ by their pattern,
 * so that colour is not the only cue.
 */
export function levelFill(l: StatusLevel | null): string {
  const angle = l === 'notice' ? 45 : l === 'fault' ? 0 : null
  if (angle === null) return levelColor(l)
  const c = levelColor(l)
  return `repeating-linear-gradient(${angle}deg, ${c} 0 3px, color-mix(in srgb, ${c} 45%, transparent) 3px 5px)`
}

/** Days of a range of n days ending today, oldest first. */
export function statusDays(today: LocalDate, n: number): LocalDate[] {
  return Array.from({ length: n }, (_, i) => addDays(today, i + 1 - n))
}

/** The newest change (null when nothing is stored). */
export function newest<T extends LevelAt>(changes: T[]): T | null {
  let out: T | null = null
  for (const c of changes) if (!out || Date.parse(c.at) > Date.parse(out.at)) out = c
  return out
}

/** A state of a day with how long it lasted, as the hover card of a bar shows it. */
export interface DaySpan {
  key: string
  level: StatusLevel
  ms: number
}

/** The levels and hover states of the bars of `days`; `key` names a state. */
export function dayBars(
  answer: StatusDay[],
  days: LocalDate[],
  key: (s: StatusSpan) => string,
): { levels: (StatusLevel | null)[]; spans: DaySpan[][] } {
  const byDate = new Map(answer.map((d) => [d.date, d]))
  return {
    levels: days.map((d) => byDate.get(d)?.level ?? null),
    spans: days.map((d) =>
      (byDate.get(d)?.spans ?? []).map((s) => ({ key: key(s), level: s.level, ms: s.ms })),
    ),
  }
}

/** The warnings, faults and outages that began before `day` and still held when it began. */
export function carried(events: StatusEvent[], day: LocalDate): StatusEvent[] {
  const registers = [...new Set(events.map((e) => e.register))]
  return registers.flatMap((r) => {
    const last = newest(events.filter((e) => e.register === r && e.at.slice(0, 10) < day))
    return last && last.level !== 'ok' && last.level !== 'none' ? [last] : []
  })
}
