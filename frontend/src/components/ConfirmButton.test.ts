import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import ConfirmButton from './ConfirmButton.vue'

const at = (timeStamp: number) => {
  const e = new MouseEvent('click', { bubbles: true })
  Object.defineProperty(e, 'timeStamp', { value: timeStamp })
  return e
}

describe('ConfirmButton', () => {
  it('asks by name and does not take a double-click as the answer', async () => {
    const w = mount(ConfirmButton, { props: { label: 'Delete', question: 'Delete user anna?' } })
    const click = async (t: number) => {
      w.element.dispatchEvent(at(t))
      await w.vm.$nextTick()
    }
    await click(1000)
    expect(w.text()).toBe('Delete user anna?')
    await click(1100)
    expect(w.emitted('confirm')).toBeUndefined()
    await click(2000)
    expect(w.emitted('confirm')).toHaveLength(1)
  })
})
