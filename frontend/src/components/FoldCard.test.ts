import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import FoldCard from './FoldCard.vue'

const media = (matches: boolean) =>
  vi.stubGlobal('matchMedia', () => ({
    matches,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))

afterEach(() => vi.unstubAllGlobals())

describe('FoldCard', () => {
  it('folds on phones and is a plain card elsewhere', () => {
    const card = () => mount(FoldCard, { props: { title: 'T' }, slots: { default: 'body' } })
    media(true)
    expect(card().find('details').exists()).toBe(true)
    media(false)
    const desktop = card()
    expect(desktop.find('details').exists()).toBe(false)
    expect(desktop.text()).toContain('body')
  })
})
