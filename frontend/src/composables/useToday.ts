import { computed, onScopeDispose, ref, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { todayIn } from '@/format/localdate'
import { useVisibility } from './useVisibility'

const everyMs = 60_000

/** Today in timeZone ('' while unknown); it moves on at midnight also on an open page. */
export function useToday(timeZone: MaybeRefOrGetter<string | undefined>) {
  const now = ref(new Date())
  const visible = useVisibility()
  const tick = (): void => {
    now.value = new Date()
  }
  const timer = setInterval(tick, everyMs)
  watch(visible, tick)
  onScopeDispose(() => clearInterval(timer))
  return computed(() => {
    const tz = toValue(timeZone)
    return tz ? todayIn(tz, now.value) : ''
  })
}
