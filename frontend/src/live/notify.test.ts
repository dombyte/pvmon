import { describe, expect, it, vi } from 'vitest'
import { createNotifier } from './notify'

const frame = (level: string, code = 1) =>
  ({ type: 'status', device: 'wr1', register: 'operating', code, level }) as const

describe('notifier', () => {
  it('tells each new fault once', () => {
    const show = vi.fn()
    const n = createNotifier(() => true, show)
    n.status(frame('notice'))
    n.status(frame('fault'))
    n.status(frame('fault'))
    expect(show).toHaveBeenCalledTimes(1)
    n.status(frame('fault', 2))
    n.status(frame('ok'))
    n.status(frame('fault', 2))
    expect(show).toHaveBeenCalledTimes(3)
  })

  it('tells stale devices, not offline ones', () => {
    const show = vi.fn()
    const n = createNotifier(() => true, show)
    n.deviceState('wr1', 'offline')
    n.deviceState('wr1', 'stale')
    expect(show).toHaveBeenCalledExactlyOnceWith({ tag: 'wr1', device: 'wr1' })
  })

  it('keeps quiet when not wanted, also later for the same fault', () => {
    let wanted = false
    const show = vi.fn()
    const n = createNotifier(() => wanted, show)
    n.status(frame('fault'))
    wanted = true
    n.status(frame('fault'))
    expect(show).not.toHaveBeenCalled()
  })
})
