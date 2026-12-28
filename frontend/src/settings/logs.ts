// What the system log shows: pure filtering of the lines the server kept.
import type { LogEntry } from '@/api/types'

export type LevelFilter = 'all' | 'warn' | 'error'
export const levelFilters: LevelFilter[] = ['all', 'warn', 'error']

export interface LogFilter {
  level: LevelFilter
  /** Empty = every one. */
  component: string
  device: string
  text: string
}

const errors = ['error', 'fatal', 'panic']
const levels: Record<LevelFilter, (l: string) => boolean> = {
  all: () => true,
  warn: (l) => l === 'warn' || errors.includes(l),
  error: (l) => errors.includes(l),
}

/** The lines the filter keeps, in the order they came. */
export function filterLogs<T extends LogEntry>(entries: T[], f: LogFilter): T[] {
  const text = f.text.trim().toLowerCase()
  return entries.filter(
    (e) =>
      levels[f.level](e.level) &&
      (!f.component || e.component === f.component) &&
      (!f.device || e.device === f.device) &&
      (!text || JSON.stringify(e).toLowerCase().includes(text)),
  )
}

/** The values a field takes, sorted, for its select. The chosen one stays when no line has
 * it any more: the select would else show "all" while the filter still holds it. */
export function valuesOf(
  entries: LogEntry[],
  field: 'component' | 'device',
  chosen = '',
): string[] {
  const all = entries.flatMap((e) => e[field] ?? [])
  return [...new Set(chosen ? [...all, chosen] : all)].sort()
}

/** The fields a row does not show already. */
export function otherFields(e: LogEntry): Record<string, unknown> {
  const shown = ['time', 'level', 'message', 'component', 'device']
  return Object.fromEntries(Object.entries(e).filter(([k]) => !shown.includes(k)))
}
