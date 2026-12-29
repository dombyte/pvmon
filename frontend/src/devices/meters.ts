// The values card of a device (spec 11.3 Devices): its meters grouped by kind, each with
// power, charge, energy and the other values apart. Pure.
import type { ChannelTable } from './channels'

type Row = ChannelTable['rows'][number]
type Channel = NonNullable<Row['cells'][string]>

export interface MeterView {
  block: Row['block']
  power?: Channel
  soc?: Channel
  /** What a charger does ("charging"). */
  state?: Channel
  energy: Channel[]
  details: Channel[]
}

// The order of the groups; kinds that are not named follow.
const order = ['pv', 'battery', 'grid', 'backup']
const rank = (k: string) => (order.includes(k) ? order.indexOf(k) : order.length)

/** Groups by the kind of each meter; meters keep their order. */
export function meterGroups(table: ChannelTable, kindOf: (b: Row['block']) => string) {
  const groups = new Map<string, MeterView[]>()
  for (const { block, cells } of table.rows) {
    const of = (names: string[]) => names.flatMap((n) => cells[n] ?? [])
    const energy = ['energy_in', 'energy_out']
    const main = ['power', 'soc', 'state', ...energy]
    const view: MeterView = {
      block,
      power: cells.power,
      soc: cells.soc,
      state: cells.state,
      energy: of(energy),
      details: of(table.columns.filter((c) => !main.includes(c))),
    }
    const kind = kindOf(block)
    groups.set(kind, [...(groups.get(kind) ?? []), view])
  }
  return [...groups]
    .sort(([a], [b]) => rank(a) - rank(b))
    .map(([kind, meters]) => ({ kind, meters }))
}
