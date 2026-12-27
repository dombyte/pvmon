// Draw timing of the charts (spec 11.7). Pure.

export const drawMs = 400

/**
 * Animation of series `n` of a stack: its segment starts when the one below it is complete, so
 * a stacked bar grows from zero as one bar. ECharts stacks positive and negative values apart.
 */
export function stackGrowth(stack: (number | null)[][], n: number) {
  const span = (i: number) => {
    const v = stack[n]?.[i] ?? 0
    const sameSign = stack.map((s) => s[i] ?? 0).map((w) => (w * v > 0 ? Math.abs(w) : 0))
    const total = sameSign.reduce((a, b) => a + b, 0)
    if (total === 0) return { delay: 0, duration: 0 }
    const below = sameSign.slice(0, n).reduce((a, b) => a + b, 0)
    return { delay: (drawMs * below) / total, duration: (drawMs * Math.abs(v)) / total }
  }
  return {
    // Linear: the speed must not change where one colour ends and the next begins.
    animationEasing: 'linear',
    animationDelay: (i: number) => span(i).delay,
    animationDuration: (i: number) => span(i).duration,
  }
}

interface Drawn {
  animationDurationUpdate?: number
  xAxis?: { data?: unknown[] }
  series?: { name?: string; data?: unknown[] }[]
}

const value = (item: unknown) => (item as { value?: unknown } | null)?.value ?? item

/** Label and values of each column. */
function columns({ xAxis, series = [] }: Drawn): string[] {
  return (xAxis?.data ?? []).map((label, i) =>
    JSON.stringify([label, series.map((s) => [s.name, value(s.data?.[i])])]),
  )
}

const empty = ({ series = [] }: Drawn) => series.every((s) => !s.data?.some((v) => v != null))

/**
 * True when the bars of a chart without update animation must grow from zero again: ECharts
 * has no stagger for an update, so segments would move apart. One changed column is live
 * data and is not worth a redraw, unless the chart was empty.
 */
export function regrows(before: object | null, after: object): boolean {
  if (!before || (after as Drawn).animationDurationUpdate !== 0) return false
  const a = columns(before)
  const b = columns(after)
  const length = Math.max(a.length, b.length)
  const changed = Array.from({ length }, (_, i) => a[i] !== b[i]).filter(Boolean).length
  return changed > (empty(before) ? 0 : 1)
}
