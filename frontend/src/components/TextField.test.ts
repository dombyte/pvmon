import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import TextField from './TextField.vue'

describe('TextField', () => {
  it('emits text also from a number input', async () => {
    const w = mount(TextField, { props: { label: 'Port', type: 'number', modelValue: '' } })
    await w.find('input').setValue('10.05')
    expect(w.emitted('update:modelValue')).toEqual([['10.05']])
  })
})
