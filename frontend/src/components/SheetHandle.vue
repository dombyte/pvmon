<script setup lang="ts">
// The grab handle of a phone sheet (spec 11.3): it stays on top while the sheet scrolls,
// and a swipe down on it or on the title closes the sheet. For pointers only: "Done" and
// Escape are the accessible ways.
import { onMounted, ref } from 'vue'

/** Share of the sheet height, or speed in px/ms, from which a release closes. */
const closeShare = 0.25
const flickSpeed = 0.5
/** A flick shorter than this is a shaky tap. */
const flickMin = 16
/** A finger that rested this long before the release did not flick. */
const restMs = 100
const slideMs = 200

const root = ref<HTMLElement | null>(null)
let drag: { id: number; from: number; y: number; at: number; speed: number } | null = null

const sheet = () => root.value?.closest('dialog') ?? null
const offset = (y: number) => Math.max(0, y - (drag?.from ?? y))

// A sheet closed mid-drag may never see the release: the next opening starts clean.
onMounted(() => {
  const dialog = sheet()
  dialog?.addEventListener('close', () => {
    drag = null
    dialog.style.translate = ''
  })
})

function down(e: PointerEvent): void {
  if (drag || e.button !== 0) return
  drag = { id: e.pointerId, from: e.clientY, y: e.clientY, at: e.timeStamp, speed: 0 }
  ;(e.currentTarget as Element).setPointerCapture?.(e.pointerId)
}
function move(e: PointerEvent): void {
  const dialog = sheet()
  if (!drag || e.pointerId !== drag.id || !dialog) return
  if (e.timeStamp > drag.at) drag.speed = (e.clientY - drag.y) / (e.timeStamp - drag.at)
  drag.y = e.clientY
  drag.at = e.timeStamp
  dialog.style.translate = `0 ${offset(e.clientY)}px`
}
function up(e: PointerEvent): void {
  const dialog = sheet()
  if (!drag || e.pointerId !== drag.id || !dialog) return
  const by = offset(e.clientY)
  const speed = e.timeStamp - drag.at < restMs ? drag.speed : 0
  const far = by > dialog.getBoundingClientRect().height * closeShare
  const close = e.type === 'pointerup' && (far || (speed > flickSpeed && by > flickMin))
  drag = null
  void settle(dialog, by, close)
}
/** Null where the browser cannot animate a backdrop: it throws, and the sheet must close. */
function fadeBackdrop(dialog: HTMLDialogElement, timing: KeyframeAnimationOptions) {
  try {
    const to = { ...timing, pseudoElement: '::backdrop' }
    return dialog.animate([{ opacity: 1 }, { opacity: 0 }], to)
  } catch {
    return null
  }
}
/** Slides the sheet out and closes it, or back into place. */
async function settle(dialog: HTMLDialogElement, by: number, close: boolean): Promise<void> {
  dialog.style.translate = ''
  const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const timing: KeyframeAnimationOptions = {
    duration: still ? 0 : slideMs,
    easing: 'ease-out',
    fill: 'forwards',
  }
  const slide = dialog.animate(
    [{ translate: `0 ${by}px` }, { translate: close ? '0 100%' : '0 0' }],
    timing,
  )
  const fade = close ? fadeBackdrop(dialog, timing) : null
  // A cancelled animation rejects: the sheet is then gone already.
  await slide.finished.catch(() => undefined)
  if (close) dialog.close()
  // Cleared, so the next opening starts in place.
  slide.cancel()
  fade?.cancel()
}
</script>

<template>
  <div ref="root" class="sticky top-0 z-20 h-[13px] shrink-0 bg-card-solid" aria-hidden="true">
    <span class="mx-auto block h-[5px] w-9 translate-y-2 rounded-full bg-fill" />
    <!-- Taller than the handle, over the title: a thumb hits it. No touch defaults: after a
         fast flick, Chromium would take the next tap only to stop its fling. -->
    <div
      class="grab absolute inset-x-0 top-0 h-12"
      @pointerdown="down"
      @pointermove="move"
      @pointerup="up"
      @pointercancel="up"
      @touchstart.prevent
    />
  </div>
</template>

<style scoped>
/* Not the utility class: the global touch-action rule would win over it. */
.grab {
  touch-action: none;
}
</style>
