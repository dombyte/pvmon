import { describe, expect, it } from 'vitest'
import { lockPageBehindDialog } from './dialogScroll'

lockPageBehindDialog(document)

/** A box with the given content height in a 100 px window. */
function box(tag: string, content: number, overflow = 'auto'): HTMLElement {
  const el = document.createElement(tag)
  el.style.overflowY = overflow
  Object.defineProperties(el, {
    scrollHeight: { value: content },
    clientHeight: { value: 100 },
  })
  el.getBoundingClientRect = () => ({ left: 0, right: 100, top: 200, bottom: 300 }) as DOMRect
  return el
}

function swipe(el: Element, y = 250, cancelable = true): boolean {
  const e = new Event('touchmove', { bubbles: true, cancelable })
  Object.defineProperty(e, 'changedTouches', { value: [{ clientX: 50, clientY: y }] })
  el.dispatchEvent(e)
  return e.defaultPrevented
}

function sheet(content: number, list = 0, overflow = 'auto') {
  const dialog = box('dialog', content)
  const inner = box('ul', list, overflow)
  const row = document.createElement('li')
  inner.append(row)
  dialog.append(inner)
  document.body.replaceChildren(dialog)
  return { dialog, row }
}

describe('lockPageBehindDialog', () => {
  it('cancels a swipe on a sheet that fits', () => {
    const { dialog, row } = sheet(100)
    expect(swipe(row)).toBe(true)
    expect(swipe(dialog)).toBe(true)
  })

  it('leaves a long sheet to scroll, but not from its backdrop', () => {
    const { dialog, row } = sheet(500)
    expect(swipe(row)).toBe(false)
    expect(swipe(dialog)).toBe(false)
    expect(swipe(dialog, 50)).toBe(true)
  })

  it('leaves a long list in a short sheet to scroll', () => {
    expect(swipe(sheet(100, 500).row)).toBe(false)
  })

  it('does not take clipped content for scrollable', () => {
    expect(swipe(sheet(100, 500, 'hidden').row)).toBe(true)
  })

  it('leaves the page alone without a dialog, and a running scroll', () => {
    const page = box('main', 500)
    document.body.replaceChildren(page)
    expect(swipe(page)).toBe(false)
    expect(swipe(sheet(100).row, 250, false)).toBe(false)
  })
})
