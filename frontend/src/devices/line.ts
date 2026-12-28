// The one state line of a device (spec 11.3 Devices): the worst of its connection state and
// its current level, with since when. Pure.
import type { DeviceState, StatusLevel } from '@/api/types'
import { levelColor, type LevelAt } from './status'
import { stateColor } from './state'

export interface DeviceLine {
  /** The warning or fault to name; null names the connection state. */
  level: Extract<StatusLevel, 'notice' | 'fault'> | null
  color: string
  since: string | null
  /** Sort order: the higher, the more it needs a look. */
  rank: number
}

const stateRank: Record<DeviceState, number> = { online: 0, unconfigured: 1, stale: 3, offline: 5 }

export function deviceLine(state: DeviceState, last: LevelAt | null): DeviceLine {
  const warns = state === 'online' && (last?.level === 'notice' || last?.level === 'fault')
  const level = warns ? (last.level as 'notice' | 'fault') : null
  // Changes load more slowly than states. An older "offline" or "pvmon stopped" says nothing
  // about since when a device is back, anything but "offline" nothing about since when it is
  // away: while it is, the server reports no other level.
  const stale =
    state === 'online'
      ? last?.level === 'offline' || last?.level === 'none'
      : state === 'offline'
        ? last?.level !== 'offline'
        : last?.level === 'ok' || last?.level === 'none'
  return {
    level,
    color: level ? levelColor(level) : stateColor[state],
    since: last && !stale ? last.at : null,
    rank: level ? (level === 'fault' ? 4 : 2) : stateRank[state],
  }
}
