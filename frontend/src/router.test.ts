import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { createAppRouter, recheckSession, redirectFor } from './router'
import { useSessionStore } from './stores/session'

const page = (name: string, admin = false) => ({ name, fullPath: `/${name}?x=1`, meta: { admin } })
const open = { setupRequired: false, loggedIn: false, canRead: true }
const closed = { setupRequired: false, loggedIn: false, canRead: false }
const admin = { setupRequired: false, loggedIn: true, canRead: true }

describe('redirectFor', () => {
  it('sends everything to setup while no user exists', () => {
    const s = { ...closed, setupRequired: true }
    expect(redirectFor(page('overview'), s)).toEqual({ name: 'setup' })
    expect(redirectFor(page('login'), s)).toEqual({ name: 'setup' })
    expect(redirectFor(page('setup'), s)).toBe(true)
  })

  it('leaves setup once it is done', () => {
    expect(redirectFor(page('setup'), open)).toEqual({ name: 'overview' })
  })

  it('opens data pages with public read and asks for a login otherwise', () => {
    expect(redirectFor(page('day'), open)).toBe(true)
    expect(redirectFor(page('day'), closed)).toEqual({
      name: 'login',
      query: { next: '/day?x=1' },
    })
  })

  it('needs a login for admin pages', () => {
    expect(redirectFor(page('settings', true), open)).toEqual({
      name: 'login',
      query: { next: '/settings?x=1' },
    })
    expect(redirectFor(page('settings', true), admin)).toBe(true)
  })

  it('opens the settings themselves and their App area without a login', () => {
    const settings = (section?: string) => ({
      name: 'settings',
      fullPath: '/settings',
      query: section ? { section } : {},
      meta: { admin: true, open: 'app' },
    })
    expect(redirectFor(settings(), open)).toBe(true)
    expect(redirectFor(settings('app'), open)).toBe(true)
    expect(redirectFor(settings('app'), closed)).toEqual({
      name: 'login',
      query: { next: '/settings' },
    })
    expect(redirectFor(settings('plant'), open)).toEqual({
      name: 'login',
      query: { next: '/settings' },
    })
  })

  it('skips the login page when logged in', () => {
    expect(redirectFor(page('login'), admin)).toEqual({ name: 'overview' })
    expect(redirectFor(page('login'), closed)).toBe(true)
  })
})

describe('recheckSession', () => {
  it('goes to the login when the session of a protected page has ended', async () => {
    setActivePinia(createPinia())
    const answer = (user: object | null) =>
      new Response(JSON.stringify({ user, public_read: false, setup_required: false }))
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValueOnce(answer({ id: 1 })).mockResolvedValueOnce(answer(null)),
    )
    const router = createAppRouter()
    await useSessionStore().load()
    await router.push('/day')
    await recheckSession(router)
    expect(router.currentRoute.value.name).toBe('login')
    vi.unstubAllGlobals()
  })

  it('asks an anonymous viewer to log in once public read is switched off', async () => {
    setActivePinia(createPinia())
    const answer = (open: boolean) =>
      new Response(JSON.stringify({ user: null, public_read: open, setup_required: false }))
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValueOnce(answer(true)).mockResolvedValueOnce(answer(false)),
    )
    const router = createAppRouter()
    await useSessionStore().load()
    await router.push('/day')
    await recheckSession(router)
    expect(router.currentRoute.value.name).toBe('login')
    vi.unstubAllGlobals()
  })
})
