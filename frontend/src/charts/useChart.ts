import type { EChartsCoreOption, EChartsType } from 'echarts/core'
import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import { useMediaQuery } from '@/composables/useMediaQuery'
import { useResizeObserver } from '@/composables/useResizeObserver'
import { useOffscreenMark } from './useOffscreenMark'
import { regrows } from './stackGrowth'
import { chartTheme, useTokens, type Tokens } from './tokens'

type Lib = typeof import('./echarts')

/**
 * Mounts an ECharts instance on `el` (spec 11.7). ECharts is imported on first use, the
 * option is rebuilt from `build` whenever its inputs or the theme change, the theme is
 * swapped at runtime and a tap outside the chart closes its tooltip. `onSelect` gets the
 * category index of a click or tap anywhere in the plot area (not only on a bar); charts
 * with the same `group` share crosshair and tooltip position by category index. Charts
 * with different categories link through `onPoint` (the category under the pointer, null
 * outside the plot) and `showAt` of the other one.
 */
export function useChart(
  el: Ref<HTMLElement | null>,
  build: (t: Tokens, animate: boolean) => EChartsCoreOption | null,
  opts: {
    onSelect?: (index: number) => void
    onPoint?: (index: number | null) => void
    group?: string
  } = {},
) {
  const tokens = useTokens()
  const reducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)')
  const lib = shallowRef<Lib | null>(null)
  const failed = ref(false)
  let chart: EChartsType | null = null

  import('./echarts').then(
    (m) => (lib.value = m),
    () => (failed.value = true),
  )

  const option = computed(() => build(tokens.value, !reducedMotion.value))
  let drawn: EChartsCoreOption | null = null
  function render(): void {
    if (!chart || !option.value) return
    // Without animation, so the old bars go at once and do not fade over the new ones.
    if (regrows(drawn, option.value)) {
      chart.setOption({ animation: false, series: [] }, { notMerge: true })
    }
    drawn = option.value
    chart.setOption(drawn, { notMerge: true })
  }

  watch(
    [lib, el],
    ([l, node]) => {
      chart?.dispose()
      drawn = null
      chart = l && node ? l.init(node, chartTheme(tokens.value), { renderer: 'svg' }) : null
      if (chart && opts.onSelect) listenSelect(chart, opts.onSelect)
      if (chart && opts.onPoint) listenPoint(chart, opts.onPoint)
      if (chart && l && opts.group) {
        chart.group = opts.group
        l.connect(opts.group)
      }
      render()
    },
    { flush: 'post' },
  )
  type Pointer = { offsetX: number; offsetY: number }
  function indexAt(c: EChartsType, e: Pointer): number | null {
    const pt = [e.offsetX, e.offsetY]
    // A chart without data yet has no grid to ask.
    if (!drawn || !c.containPixel('grid', pt)) return null
    const [index] = c.convertFromPixel({ seriesIndex: 0 }, pt) as number[]
    return index !== undefined && index >= 0 ? Math.round(index) : null
  }
  function listenSelect(c: EChartsType, f: (index: number) => void): void {
    c.getZr().on('click', (e: Pointer) => {
      const index = indexAt(c, e)
      if (index !== null) f(index)
    })
  }
  function listenPoint(c: EChartsType, f: (index: number | null) => void): void {
    const point = (e: Pointer) => f(indexAt(c, e))
    c.getZr().on('mousemove', point)
    c.getZr().on('click', point)
    c.getZr().on('globalout', () => f(null))
  }
  /** Crosshair and tooltip at a category, by position: it works without a value there. */
  function showAt(index: number | null): void {
    if (!chart || !drawn) return
    if (index === null) return chart.dispatchAction({ type: 'hideTip' })
    const x = chart.convertToPixel({ xAxisIndex: 0 }, index)
    chart.dispatchAction({ type: 'showTip', x, y: chart.getHeight() / 2 })
  }
  watch(tokens, (t) => chart?.setTheme(chartTheme(t)))
  watch(option, render)
  useResizeObserver(el, () => chart?.resize())
  useOffscreenMark(el)

  function onPointerDown(ev: PointerEvent): void {
    if (chart && el.value && !el.value.contains(ev.target as Node)) {
      chart.dispatchAction({ type: 'hideTip' })
    }
  }
  document.addEventListener('pointerdown', onPointerDown)
  onScopeDispose(() => {
    document.removeEventListener('pointerdown', onPointerDown)
    chart?.dispose()
    chart = null
  })
  return { failed, showAt }
}
