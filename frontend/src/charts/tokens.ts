// Graphite tokens for charts (spec 11.7, 11.9): ECharts needs real colours, so they are
// read from the CSS custom properties and re-read whenever the theme changes.
import { nextTick, onScopeDispose, shallowRef, watch, type Ref } from 'vue'
import { useMediaQuery } from '@/composables/useMediaQuery'
import { drawMs } from './stackGrowth'
import { usePreferencesStore } from '@/stores/preferences'

const names = ['ink', 'ink-2', 'tile', 'line', 'well', 'pv', 'home', 'grid', 'ev', 'heatpump', 'heater', 'other', 'battery', 'accent'] as const
type Token = (typeof names)[number]
export type Tokens = Record<Token, string>

function readTokens(): Tokens {
  const style = getComputedStyle(document.documentElement)
  return Object.fromEntries(
    names.map((n) => [n, style.getPropertyValue(`--${n}`).trim()]),
  ) as Tokens
}

/** Current token values; updates after a theme choice or an OS scheme change. */
export function useTokens(): Ref<Tokens> {
  const prefs = usePreferencesStore()
  const dark = useMediaQuery('(prefers-color-scheme: dark)')
  const tokens = shallowRef(readTokens())
  // The store sets data-theme in its own watcher; read after the DOM has it.
  const stop = watch([() => prefs.theme, dark], () => {
    void nextTick(() => (tokens.value = readTokens()))
  })
  onScopeDispose(stop)
  return tokens
}

/** The ECharts theme built from the tokens (axes, labels, tooltip). */
export function chartTheme(t: Tokens): object {
  const label = { color: t['ink-2'], fontSize: 12 }
  return {
    backgroundColor: 'transparent',
    animationDuration: drawMs,
    animationDurationUpdate: 300,
    animationEasing: 'cubicOut',
    animationEasingUpdate: 'cubicOut',
    textStyle: { color: t['ink-2'], fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif" },
    categoryAxis: {
      axisLine: { lineStyle: { color: t.line } },
      axisTick: { show: false },
      axisLabel: label,
      splitLine: { show: false },
    },
    valueAxis: {
      axisLine: { show: false },
      axisLabel: label,
      splitLine: { lineStyle: { color: t.line } },
    },
    tooltip: {
      borderColor: t.line,
      borderRadius: 12,
      // ECharts would glide to its place: a tooltip that grows from empty sticks out of the
      // chart meanwhile, widens the page and a running swipe moves it.
      transitionDuration: 0,
      // Reduced motion gives every element a short transition (main.css): none here either.
      // As .float in main.css: the inline style of ECharts wins over a class. The z-index
      // keeps the tooltip below the bottom bar and the update notice.
      extraCssText: 'background:var(--float);backdrop-filter:var(--float-blur);z-index:5;transition-property:none!important',
      textStyle: { color: t.ink, fontSize: 13 },
    },
  }
}

/** Token of a loadpoint category; wallboxes use `ev`, unknown categories `other`. */
export function categoryToken(cat: string): 'ev' | 'heatpump' | 'heater' | 'other' {
  switch (cat) {
    case 'wallbox':
      return 'ev'
    case 'heatpump':
    case 'heater':
      return cat
    default:
      return 'other'
  }
}

/** Axes print one decimal: a smaller step would repeat labels ("0 0 0" on a new site). */
export const axisStep = 0.1
