import { describe, expect, it } from 'vitest'
import type { ProfileInfo } from '@/api/types'
import { matching, profileName } from './profiles'

const p = (id: string, vendor: string, models: string[]) =>
  ({ id, vendor, models }) as unknown as ProfileInfo
const list = [p('solis/s6-hybrid', 'Solis', ['S6-EH3P']), p('shelly/pro-3em', 'Shelly', [])]

describe('profiles', () => {
  it('names a profile by vendor and models', () => {
    expect(list.map(profileName)).toEqual(['Solis S6-EH3P', 'Shelly'])
  })

  it('searches all words in name and ID', () => {
    expect(matching(list, '')).toHaveLength(2)
    expect(matching(list, 'pro SHELLY').map((x) => x.id)).toEqual(['shelly/pro-3em'])
    expect(matching(list, 's6 shelly')).toEqual([])
  })
})
