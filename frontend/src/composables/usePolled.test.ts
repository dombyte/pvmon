import { flushPromises } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { effectScope, ref } from 'vue'
import { usePolled } from './usePolled'

describe('usePolled', () => {
  it('clears the data when another query fails, not when a reload of it fails', async () => {
    const query = ref('monday')
    let fail = false
    const fetcher = async (q: string) => {
      if (fail) throw new Error('down')
      return q
    }
    const scope = effectScope()
    const polled = scope.run(() => usePolled(query, fetcher, 0))!
    await flushPromises()
    fail = true
    await polled.reload()
    expect(polled.data.value).toBe('monday')
    query.value = 'tuesday'
    await flushPromises()
    expect(polled.data.value).toBeNull()
    scope.stop()
  })
})
