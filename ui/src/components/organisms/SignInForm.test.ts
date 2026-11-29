import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import SignInForm from './SignInForm.vue'

describe('SignInForm', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('labels the fields for password managers', () => {
    document.documentElement.lang = 'en'
    const form = mount(SignInForm)
    const user = form.get('#signin-username')
    const pass = form.get('#signin-password')
    expect(user.attributes('autocomplete')).toBe('username')
    expect(pass.attributes('autocomplete')).toBe('current-password')
    expect(pass.attributes('type')).toBe('password')
    expect(form.get('label[for="signin-username"]').text()).toBe('Username')
    expect(form.get('label[for="signin-password"]').text()).toBe('Password')
    expect(form.get('button').attributes('type')).toBe('submit')
    expect(form.find('[role="alert"]').exists()).toBe(false)
  })

  it('emits the values when the form is sent (Enter)', async () => {
    const form = mount(SignInForm)
    await form.get('#signin-username').setValue('aiko')
    await form.get('#signin-password').setValue('pw-12345678')
    await form.get('form').trigger('submit')
    expect(form.emitted('submit')).toEqual([['aiko', 'pw-12345678']])
  })

  it('does not send twice while pending', async () => {
    document.documentElement.lang = 'ja'
    const form = mount(SignInForm, { props: { pending: true } })
    expect(form.get('button').attributes('disabled')).toBeDefined()
    expect(form.get('button').text()).toBe('ログインしています…')
    await form.get('form').trigger('submit')
    expect(form.emitted('submit')).toBeUndefined()
  })

  it('shows the error and marks both fields', () => {
    const form = mount(SignInForm, { props: { error: 'Nope' } })
    expect(form.get('[role="alert"]').text()).toBe('Nope')
    expect(form.get('#signin-username').attributes('aria-invalid')).toBe('true')
    expect(form.get('#signin-password').attributes('aria-invalid')).toBe('true')
  })
})
