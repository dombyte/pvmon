import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useSessionStore } from './session'

afterEach(() => vi.unstubAllGlobals())

const answer = (user: object | null) =>
  new Response(JSON.stringify({ user, public_read: true, setup_required: false }))

describe('session store', () => {
  it('deletes the kept API answers when the session ends', async () => {
    setActivePinia(createPinia())
    const remove = vi.fn(async () => true)
    vi.stubGlobal('caches', { delete: remove })
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValueOnce(answer({ id: 1 })).mockResolvedValueOnce(answer(null)),
    )
    const session = useSessionStore()
    await session.load()
    expect(remove).not.toHaveBeenCalled()
    await session.load()
    expect(remove).toHaveBeenCalledWith('pvmon-api')
  })
})
