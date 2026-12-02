// Choosing a device profile. Pure.
import type { ProfileInfo } from '@/api/types'

/** The choice that stands for a profile file on the server. */
export const localFile = '__file__'

export const profileName = (p: ProfileInfo) => `${p.vendor} ${p.models.join(', ')}`.trim()

/** Profiles whose name or ID holds every word of the query. */
export function matching(list: ProfileInfo[], query: string): ProfileInfo[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  return list.filter((p) => {
    const text = `${profileName(p)} ${p.id}`.toLowerCase()
    return words.every((w) => text.includes(w))
  })
}
