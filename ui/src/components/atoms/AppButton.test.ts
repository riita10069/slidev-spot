import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import AppButton from './AppButton.vue'

describe('AppButton', () => {
  it('is a primary type=button by default', () => {
    const button = mount(AppButton, { slots: { default: 'Copy' } })
    expect(button.classes()).toContain('variant-primary')
    expect(button.attributes('type')).toBe('button')
    expect(button.text()).toBe('Copy')
  })

  it('passes disabled through to the native button', () => {
    const button = mount(AppButton, { attrs: { disabled: true } })
    expect((button.element as HTMLButtonElement).disabled).toBe(true)
  })

  it('is a link styled as the button when it has an href', () => {
    const link = mount(AppButton, { props: { href: '/auth/oidc/start?next=%2F' }, slots: { default: 'Go' } })
    expect(link.element.tagName).toBe('A')
    expect(link.attributes('href')).toBe('/auth/oidc/start?next=%2F')
    expect(link.attributes('type')).toBeUndefined()
    expect(link.classes()).toContain('variant-primary')
  })
})
