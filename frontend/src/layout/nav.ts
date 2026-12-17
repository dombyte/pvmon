import {
  Activity,
  CalendarDays,
  ChartColumn,
  Cpu,
  FileText,
  LayoutDashboard,
  Settings,
} from '@lucide/vue'
import type { Component } from 'vue'

export interface NavItem {
  to: string
  labelKey: string
  /** Shorter label for the bottom bar, where the long one does not fit. */
  shortKey?: string
  icon: Component
  /** Route paths that highlight this item. */
  match: readonly string[]
}

const overview: NavItem = { to: '/', labelKey: 'nav.overview', icon: LayoutDashboard, match: ['/'] }
const history: NavItem = {
  to: '/history',
  labelKey: 'nav.history',
  icon: ChartColumn,
  match: ['/history'],
}
const reports: NavItem = {
  to: '/reports',
  labelKey: 'nav.reports',
  icon: FileText,
  match: ['/reports'],
}
const devices: NavItem = { to: '/devices', labelKey: 'nav.devices', icon: Cpu, match: ['/devices'] }
const day: NavItem = {
  to: '/day',
  labelKey: 'nav.day',
  shortKey: 'nav.dayShort',
  icon: CalendarDays,
  match: ['/day'],
}

export const desktopNav: readonly NavItem[] = [
  overview,
  day,
  history,
  reports,
  devices,
  { to: '/status', labelKey: 'nav.status', icon: Activity, match: ['/status'] },
  { to: '/settings', labelKey: 'nav.settings', icon: Settings, match: ['/settings'] },
]

// The daily pages sit in the bar; the fifth item opens the "More" menu.
export const compactNav: readonly NavItem[] = [overview, day, history, reports]

/** Entries of the compact "More" menu (spec 11.3). */
export const moreNav: readonly NavItem[] = desktopNav.filter((i) =>
  ['/devices', '/status', '/settings'].includes(i.to),
)

export function isActive(item: NavItem, path: string): boolean {
  return item.match.some((m) => (m === '/' ? path === '/' : path === m || path.startsWith(`${m}/`)))
}
