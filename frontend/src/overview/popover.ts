// Where the node popover of the desktop flow opens (spec 11.5): beside its node, so the node
// stays visible. Pure: the node's box and the window in, CSS of a fixed dialog out.
import type { NodeKind } from './power'

const popoverWidth = 272
const gap = 8

interface Box {
  left: number
  right: number
  top: number
  bottom: number
}

export function popoverStyle(node: Box, kind: NodeKind, win: { w: number; h: number }) {
  // Grid is the left column: below or above it, never over the hub.
  const beside = kind !== 'grid'
  const down = win.h - (beside ? node.top : node.bottom) >= (beside ? node.bottom : node.top)
  const fits = node.right + gap + popoverWidth <= win.w - gap
  const left = !beside ? node.left : fits ? node.right + gap : node.left - gap - popoverWidth
  const wanted = down
    ? beside
      ? node.top
      : node.bottom + gap
    : win.h - (beside ? node.bottom : node.top - gap)
  // A node that is partly scrolled away must not take the dialog out of the window.
  const edge = Math.max(gap, wanted)
  return {
    margin: '0',
    width: `${popoverWidth}px`,
    left: `${Math.max(gap, left)}px`,
    right: 'auto',
    top: down ? `${edge}px` : 'auto',
    bottom: down ? 'auto' : `${edge}px`,
    maxHeight: `${win.h - edge - gap}px`,
  }
}
