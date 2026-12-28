// The log lines of this page: the ones loaded, then the new ones every few seconds.
import { onScopeDispose, ref, shallowRef } from 'vue'
import { errorKey, fetchLogs } from '@/api/client'
import type { LogEntry } from '@/api/types'
import { useVisibility } from '@/composables/useVisibility'

const everyMs = 3000
const timeoutMs = 10_000
/** As many as the server keeps. A view that stands still keeps its lines; at this many it
 * loads no more. */
const kept = 5000
const keptPaused = 10_000

export function useLogTail() {
  const lines = shallowRef<LogEntry[]>([])
  const error = ref<string | null>(null)
  const loaded = ref<Date | null>(null)
  /** ID of the newest line of a view that stands still; null = it follows. */
  const pausedAt = ref<number | null>(null)
  const visible = useVisibility()
  let cursor = ''
  let id = 0
  let busy = false
  // Beside the entry: a log line has fields of any name.
  const numbers = new WeakMap<LogEntry, number>()
  const number = (e: LogEntry) => numbers.get(e) ?? 0
  /** First lines after a hole: the server dropped lines, or restarted. */
  const gaps = new WeakSet<LogEntry>()

  async function load(): Promise<void> {
    if (busy || (pausedAt.value !== null && lines.value.length >= keptPaused)) return
    busy = true
    try {
      const res = await fetchLogs(cursor, AbortSignal.timeout(timeoutMs))
      cursor = res.cursor
      for (const e of res.entries) numbers.set(e, ++id)
      // A reset sends all the server keeps. A view that stands still keeps its lines.
      const still = pausedAt.value !== null
      const append = !res.reset || still
      const first = res.entries[0]
      if (res.reset && still && first) gaps.add(first)
      const all = append ? [...lines.value, ...res.entries] : res.entries
      if (res.reset || first) lines.value = still ? all : all.slice(-kept)
      loaded.value = new Date()
      error.value = null
    } catch (err) {
      error.value = errorKey(err)
    } finally {
      busy = false
    }
  }
  void load()
  const timer = setInterval(() => visible.value && void load(), everyMs)
  onScopeDispose(() => clearInterval(timer))

  const pause = () => {
    pausedAt.value ??= id
  }
  const follow = () => {
    pausedAt.value = null
  }
  return { lines, error, loaded, pausedAt, number, gaps, pause, follow, load }
}
