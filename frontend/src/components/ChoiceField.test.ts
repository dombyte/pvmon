import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createAppI18n } from '@/i18n'
import type { Unit } from '@/settings/duration'
import ChoiceField from './ChoiceField.vue'

function field(modelValue: string) {
  const w = mount(ChoiceField, {
    props: {
      label: 'Offline',
      modelValue,
      units: ['m', 'h'] as Unit[],
      presets: [{ value: '15m', label: '15 min' }],
      'onUpdate:modelValue': (v: string) => w.setProps({ modelValue: v }),
    },
    global: { plugins: [createAppI18n('de')], stubs: { SelectField: true } },
  })
  const pressed = () => w.findAll('button[aria-pressed="true"]').map((b) => b.text())
  return { w, pressed }
}

describe('ChoiceField', () => {
  it('marks the preset of the same length and takes a custom value', async () => {
    const { w, pressed } = field('15m0s')
    expect(pressed()).toEqual(['15 min'])
    expect(w.find('input').exists()).toBe(false)
    await w.findAll('button').at(-1)!.trigger('click')
    await w.get('input').setValue('40')
    expect(w.props('modelValue')).toBe('40m')
    expect(pressed()).toEqual(['Eigener'])
    await w.findAll('button')[0]!.trigger('click')
    expect(w.props('modelValue')).toBe('15m')
    expect(w.find('input').exists()).toBe(false)
  })

  it('shows a value no preset matches as custom', async () => {
    const { w, pressed } = field('2h0m0s')
    expect(pressed()).toEqual(['Eigener'])
    expect(w.get('input').element.value).toBe('2')
    await w.setProps({ modelValue: '45m' })
    expect(w.get('input').element.value).toBe('45')
    await w.get('input').setValue('')
    expect(w.props('modelValue')).toBe('')
  })
})
