import { effectScope } from 'vue'
import { expect, it, vi } from 'vitest'
import { fetchLogs } from '@/api/client'
import { useLogTail } from './useLogTail'

vi.mock('@/api/client', () => ({ fetchLogs: vi.fn(), errorKey: () => 'error' }))

const answer = (message: string, reset: boolean) => ({
  entries: [{ time: 't', level: 'info', message, id: 'own field' }],
  cursor: 'a:1',
  reset,
})

it('keeps the lines of a paused view over a reset and marks the hole', async () => {
  vi.mocked(fetchLogs)
    .mockResolvedValueOnce(answer('one', true))
    .mockResolvedValueOnce(answer('two', true))
    .mockResolvedValueOnce(answer('three', true))
  const scope = effectScope()
  const tail = scope.run(useLogTail)!
  const messages = () => tail.lines.value.map((e) => e.message)
  await vi.waitFor(() => expect(messages()).toEqual(['one']))
  tail.pause()
  await tail.load()
  expect(messages()).toEqual(['one', 'two'])
  expect(tail.gaps.has(tail.lines.value[1]!)).toBe(true)
  // A field of the line with any name stays as it is.
  expect(tail.lines.value[0]!.id).toBe('own field')
  tail.follow()
  await tail.load()
  expect(messages()).toEqual(['three'])
  scope.stop()
})
