// Durations as the configuration writes them ("5s", "15m0s", "10y"), for the choice
// fields of the settings. Pure.

export type Unit = 's' | 'm' | 'h' | 'd' | 'y'

const seconds: Record<Unit, number> = { s: 1, m: 60, h: 3600, d: 86_400, y: 31_536_000 }
const part = /(\d+(?:\.\d+(?=[dy]))?)(y|d|h|m(?!s)|s)/g

/** The length in seconds; null for anything else than whole parts of these units. */
export function toSeconds(text: string): number | null {
  const parts = [...text.matchAll(part)]
  if (!parts.length || parts.map((p) => p[0]).join('') !== text) return null
  return parts.reduce((sum, p) => sum + Number(p[1]) * seconds[p[2] as Unit], 0)
}

/** Whether two settings values mean the same ("15m" and "15m0s" do). */
export function sameValue(a: string, b: string): boolean {
  const x = toSeconds(a)
  return a === b || (x !== null && x === toSeconds(b))
}

/** A duration in the largest of the units that holds it exactly, else in the smallest. */
export function split(text: string, units: readonly Unit[]): { n: string; unit: Unit } {
  const smallest = units[0] ?? 's'
  const total = toSeconds(text)
  if (total === null) return { n: '', unit: smallest }
  const unit = [...units].reverse().find((u) => total % seconds[u] === 0) ?? smallest
  return { n: String(total / seconds[unit]), unit }
}
