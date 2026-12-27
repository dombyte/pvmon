// Only the dialog scrolls (spec 11.3). CSS overscroll-behavior does nothing on a box whose
// content fits, so a phone moves the page behind a short sheet: that swipe is cancelled here.

/** True when a box between the touched element and its dialog has something to scroll. */
function scrolls(target: Element, dialog: Element): boolean {
  for (let el: Element | null = target; el; el = el === dialog ? null : el.parentElement) {
    // shortcut: vertical only; check overflow-x too when a dialog gets a sideways list.
    const overflow = el.ownerDocument.defaultView?.getComputedStyle(el).overflowY
    if ((overflow === 'auto' || overflow === 'scroll') && el.scrollHeight > el.clientHeight) {
      return true
    }
  }
  return false
}

/** The backdrop sends its touches to the dialog, from outside of the dialog's box. */
function onBackdrop(e: TouchEvent, dialog: Element): boolean {
  const touch = e.changedTouches[0]
  if (e.target !== dialog || !touch) return false
  const box = dialog.getBoundingClientRect()
  return (
    touch.clientX < box.left ||
    touch.clientX > box.right ||
    touch.clientY < box.top ||
    touch.clientY > box.bottom
  )
}

export function lockPageBehindDialog(doc: Document): void {
  doc.addEventListener(
    'touchmove',
    (e) => {
      // Not cancelable: a scroll is running already.
      if (!e.cancelable || !(e.target instanceof Element)) return
      const dialog = e.target.closest('dialog')
      if (!dialog) return
      if (onBackdrop(e, dialog) || !scrolls(e.target, dialog)) e.preventDefault()
    },
    { passive: false },
  )
}
