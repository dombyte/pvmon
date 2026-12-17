// Icon and colour token of the figures that tiles show.
import { BatteryMedium, House, Plug, Sun, Zap, type LucideIcon } from '@lucide/vue'

export interface Look {
  icon: LucideIcon
  token: string
}

export const figureLook = {
  pv: { icon: Sun, token: 'pv' },
  consumption: { icon: House, token: 'home' },
  self_sufficiency: { icon: House, token: 'battery' },
  self_consumption: { icon: Sun, token: 'pv' },
  grid_import: { icon: Zap, token: 'grid' },
  grid_export: { icon: Plug, token: 'grid' },
  battery_charge: { icon: BatteryMedium, token: 'battery' },
  battery_discharge: { icon: BatteryMedium, token: 'battery' },
} satisfies Record<string, Look>
