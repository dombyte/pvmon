import { mount } from '@vue/test-utils'
import { expect, it } from 'vitest'
import SelectField from './SelectField.vue'

it('stays open when a box beside it scrolls, and closes when the page does', async () => {
  const main = document.createElement('main')
  const beside = document.createElement('div')
  document.body.append(main, beside)
  const field = mount(SelectField, {
    attachTo: main,
    props: { modelValue: 'a', options: [{ value: 'a', label: 'A' }], label: 'x' },
  })
  const button = field.get('button')
  await button.trigger('click')
  beside.dispatchEvent(new Event('scroll'))
  await field.vm.$nextTick()
  expect(button.attributes('aria-expanded')).toBe('true')
  main.dispatchEvent(new Event('scroll'))
  await field.vm.$nextTick()
  expect(button.attributes('aria-expanded')).toBe('false')
  field.unmount()
})
