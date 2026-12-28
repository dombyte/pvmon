import { describe, expect, it } from 'vitest'
import { popoverStyle } from './popover'

const win = { w: 1440, h: 900 }
const box = (left: number, top: number) => ({ left, right: left + 208, top, bottom: top + 75 })

describe('popoverStyle', () => {
  it('opens right of a node, down in the upper half and up in the lower', () => {
    expect(popoverStyle(box(445, 215), 'pv', win)).toMatchObject({ left: '661px', top: '215px' })
    expect(popoverStyle(box(445, 600), 'battery', win)).toMatchObject({
      left: '661px',
      top: 'auto',
      bottom: '225px',
      maxHeight: '667px',
    })
  })

  it('turns left where the window ends', () => {
    expect(popoverStyle(box(1100, 100), 'house', win).left).toBe('820px')
  })

  it('stays in the window beside a node that is partly scrolled away', () => {
    expect(popoverStyle(box(445, -40), 'pv', win).top).toBe('8px')
    expect(popoverStyle(box(445, 860), 'battery', win).bottom).toBe('8px')
  })

  it('stands below the grid node', () => {
    expect(popoverStyle(box(275, 322), 'grid', win)).toMatchObject({ left: '275px', top: '405px' })
  })
})
