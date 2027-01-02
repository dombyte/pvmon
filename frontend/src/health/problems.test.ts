import { describe, expect, it } from 'vitest'
import { lasting, newMemory, problemsOf, type HealthReport } from './problems'

const report = (devices: Record<string, string>, states: Record<string, string>): HealthReport => ({
  devices,
  components: Object.entries(states).map(([name, state]) => ({ name, state })),
})

describe('problemsOf', () => {
  it('names an offline device and not its collector', () => {
    const r = report({ wr1: 'offline', m: 'online' }, { 'collector:wr1+m': 'recovering' })
    expect(problemsOf(r)).toEqual([{ kind: 'device', name: 'wr1' }])
  })

  it('tells a collector that cannot record, and a failed backup', () => {
    const r = report(
      { wr1: 'online' },
      { 'collector:wr1': 'recovering', backup: 'recovering', ws: 'healthy' },
    )
    expect(problemsOf(r)).toEqual([
      { kind: 'recording', name: 'wr1' },
      { kind: 'backup', name: '' },
    ])
  })

  it('does not blame the database while a device has not answered yet', () => {
    const r = report({ wr1: 'unconfigured' }, { 'collector:wr1': 'recovering' })
    expect(problemsOf(r)).toEqual([])
  })

  it('shows a recording problem only when it lasted longer than a retry, without a pause', () => {
    const m = newMemory()
    const r = problemsOf(report({ a: 'online' }, { 'collector:a': 'recovering' }))
    expect(lasting(m, r, 100_000)).toEqual([])
    expect(lasting(m, r, 130_000)).toEqual([])
    expect(lasting(m, r, 170_000)).toEqual(r)
    expect(lasting(m, r, 900_000)).toEqual([])
  })

  it('shows an offline device and a failed backup at once', () => {
    const found = problemsOf(report({ b: 'offline' }, { backup: 'recovering' }))
    expect(lasting(newMemory(), found, 100_000)).toEqual(found)
  })
})
