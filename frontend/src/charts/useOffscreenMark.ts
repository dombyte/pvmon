// A linked chart shows its tooltip also when it is scrolled away (spec 11.7): on phones the
// mark lets main.css hide it. Only the height counts, as the history chart scrolls sideways.
import { onScopeDispose, watch, type Ref } from 'vue'

const steps = 100
const thresholds = Array.from({ length: steps + 1 }, (_, i) => i / steps)

export function useOffscreenMark(el: Ref<HTMLElement | null>): void {
  let observer: IntersectionObserver | null = null
  watch(
    el,
    (node) => {
      observer?.disconnect()
      if (!node) return
      // Only the compact layout: its bottom bar covers the page. On desktop a chart cut by
      // the window edge keeps its tooltip.
      const covered = document.querySelector<HTMLElement>('.compact-nav')?.offsetHeight
      if (!covered) return
      observer = new IntersectionObserver(
        ([e]) => {
          // A hidden chart has no box: nothing to mark.
          if (!e || !e.boundingClientRect.height) return
          const shown = e.intersectionRect.height / e.boundingClientRect.height
          node.toggleAttribute('data-offscreen', shown < 0.9)
        },
        { rootMargin: `0px 0px -${covered}px 0px`, threshold: thresholds },
      )
      observer.observe(node)
    },
    { flush: 'post', immediate: true },
  )
  onScopeDispose(() => observer?.disconnect())
}
