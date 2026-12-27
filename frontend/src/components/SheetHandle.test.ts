import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import SheetHandle from './SheetHandle.vue'

function sheet() {
  const dialog = document.createElement('dialog')
  document.body.append(dialog)
  dialog.getBoundingClientRect = () => ({ height: 400 }) as DOMRect
  dialog.animate = vi.fn(() => ({ finished: Promise.resolve(), cancel: vi.fn() })) as never
  dialog.showModal()
  const grab = mount(SheetHandle, { attachTo: dialog }).get('.grab')
  const at = async (type: string, y: number, ms: number) => {
    const e = new PointerEvent(type, { pointerId: 1, button: 0, clientY: y, bubbles: true })
    Object.defineProperty(e, 'timeStamp', { value: ms })
    grab.element.dispatchEvent(e)
    await flushPromises()
  }
  return { dialog, at }
}

describe('SheetHandle', () => {
  it.each([
    ['closes after a long drag', 150, 1000, 'pointerup', false],
    ['closes after a flick', 60, 50, 'pointerup', false],
    ['stays after a short slow drag', 60, 1000, 'pointerup', true],
    ['stays when the browser cancels', 150, 1000, 'pointercancel', true],
    ['stays after a drag upwards', -150, 1000, 'pointerup', true],
  ])('%s', async (_, by, ms, end, open) => {
    const { dialog, at } = sheet()
    await at('pointerdown', 100, 0)
    await at('pointermove', 100 + by, ms)
    await at(end, 100 + by, ms + 1)
    expect(dialog.open).toBe(open)
    expect(dialog.style.translate).toBe('')
    dialog.remove()
  })

  it('closes where the browser cannot animate the backdrop', async () => {
    const { dialog, at } = sheet()
    dialog.animate = vi.fn((_, o?: number | KeyframeAnimationOptions) => {
      if (typeof o === 'object' && o.pseudoElement) throw new SyntaxError('unsupported')
      return { finished: Promise.resolve(), cancel: vi.fn() } as never
    })
    await at('pointerdown', 100, 0)
    await at('pointermove', 250, 1000)
    await at('pointerup', 250, 1001)
    expect(dialog.open).toBe(false)
    dialog.remove()
  })

  it('forgets a drag whose sheet closed before the release', async () => {
    const { dialog, at } = sheet()
    await at('pointerdown', 100, 0)
    await at('pointermove', 160, 30)
    dialog.close()
    await flushPromises()
    dialog.showModal()
    expect(dialog.style.translate).toBe('')
    await at('pointerdown', 100, 1000)
    await at('pointermove', 250, 2000)
    await at('pointerup', 250, 2001)
    expect(dialog.open).toBe(false)
    dialog.remove()
  })

  it('follows the finger, downwards only, and ignores a rested flick', async () => {
    const { dialog, at } = sheet()
    await at('pointerdown', 100, 0)
    await at('pointermove', 60, 10)
    expect(dialog.style.translate).toBe('0 0px')
    await at('pointermove', 160, 30)
    expect(dialog.style.translate).toBe('0 60px')
    await at('pointerup', 160, 500)
    expect(dialog.open).toBe(true)
    dialog.remove()
  })
})
