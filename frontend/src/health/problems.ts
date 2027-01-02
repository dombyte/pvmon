// What stops the recording right now (spec 11.3): pure, from the answer of /health.

export interface HealthReport {
  components: { name: string; state: string }[]
  devices: Record<string, string>
}

export interface Problem {
  kind: 'device' | 'recording' | 'backup'
  /** The device, or the devices of the collector; empty for the backup. */
  name: string
}

const collector = 'collector:'
const lastsMs = 70_000
const pauseMs = 75_000

/** The problems, worst first. */
export function problemsOf(r: HealthReport): Problem[] {
  const offline = Object.keys(r.devices).filter((id) => r.devices[id] === 'offline')
  const down = r.components.filter((c) => c.state !== 'healthy')
  // A collector recovers for a device that does not answer too, also before it counts as
  // offline. It cannot record only when all its devices answer.
  const answers = (id: string) => r.devices[id] === 'online' || r.devices[id] === 'stale'
  const recording = down
    .filter((c) => c.name.startsWith(collector))
    .map((c) => c.name.slice(collector.length).split('+'))
    .filter((ids) => ids.every(answers))
  return [
    ...offline.sort().map((name): Problem => ({ kind: 'device', name })),
    ...recording.map((ids): Problem => ({ kind: 'recording', name: ids.join(', ') })),
    ...down.filter((c) => c.name === 'backup').map((): Problem => ({ kind: 'backup', name: '' })),
  ]
}

export interface Memory {
  /** When each problem was first seen, by kind and name. */
  since: Map<string, number>
  last: number
}

export const newMemory = (): Memory => ({ since: new Map(), last: 0 })

/**
 * A collector that cannot record shows only when it lasted longer than pvmon takes to retry
 * a failed write (60 s). After a pause of the polls nothing is known about the time between,
 * so it starts again. The rest shows at once: a device counts as offline only after 3
 * intervals, and a backup stays failed until one works.
 */
export function lasting(m: Memory, found: Problem[], now: number): Problem[] {
  if (now - m.last > pauseMs) m.since.clear()
  const key = (p: Problem) => `${p.kind} ${p.name}`
  m.since = new Map(found.map((p) => [key(p), m.since.get(key(p)) ?? now]))
  m.last = now
  return found.filter((p) => p.kind !== 'recording' || now - m.since.get(key(p))! >= lastsMs)
}
