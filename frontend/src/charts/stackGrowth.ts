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
