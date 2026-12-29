// The channels of a device per meter (spec 11.3 Devices), split into those with a value and
// those without, and the channel names in their display order. Pure.
import type { DeviceDetail } from '@/api/types'

type Block = DeviceDetail['blocks'][number]
type Channel = Block['channels'][number]

export interface ChannelTable {
  /** Channel names with a value in at least one meter. */
  columns: string[]
  rows: { block: Block; cells: Partial<Record<string, Channel>> }[]
  /** Channels without a value, per meter. */
  empty: { label: string; names: string[] }[]
}

const first = ['power', 'energy_in', 'energy_out', 'session_energy', 'soc', 'voltage', 'current']
const rank = (n: string) => (first.includes(n) ? first.indexOf(n) : first.length)

export function channelTable(blocks: Block[], has: (key: string) => boolean): ChannelTable {
  // Before the first values arrive nothing is "empty".
  const live = blocks.some((b) => b.channels.some((c) => has(c.key)))
  const shown = (c: Channel) => !live || has(c.key)
  const rows = blocks.map((block) => ({
    block,
    cells: Object.fromEntries(block.channels.filter(shown).map((c) => [c.name, c])),
  }))
  const columns = [...new Set(rows.flatMap((r) => Object.keys(r.cells)))].sort(
    (a, b) => rank(a) - rank(b) || a.localeCompare(b),
  )
  const empty = blocks
    .map((b) => ({ label: b.label, names: b.channels.filter((c) => !shown(c)).map((c) => c.name) }))
    .filter((e) => e.names.length > 0)
  return { columns, rows, empty }
}

const phaseName = /^(l[123])_(.+)$/

/** A channel name in the UI language; a name of a local profile stays as it is. */
export function channelLabel(name: string, known: (n: string) => string | null): string {
  const [, phase, rest] = phaseName.exec(name) ?? []
  if (phase && rest) return `${known(rest) ?? rest} ${phase.toUpperCase()}`
  return known(name) ?? name
}
