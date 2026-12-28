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
  // A view that stands still for long keeps every line and asks for no more.
  const many = { ...answer('x', false), entries: Array.from({ length: 10_000 }, () => ({ time: 't', level: 'info' })) }
  vi.mocked(fetchLogs).mockResolvedValueOnce(many)
  await tail.load()
  await tail.load()
  expect(tail.lines.value[0]!.message).toBe('one')
  expect(fetchLogs).toHaveBeenCalledTimes(3)
  tail.follow()
  vi.mocked(fetchLogs).mockResolvedValueOnce(answer('three', true))
  await tail.load()
  expect(messages()).toEqual(['three'])
  scope.stop()
})
