import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ConfirmButton from './ConfirmButton.vue'

describe('ConfirmButton', () => {
  const mounted: VueWrapper[] = []
  const mountIt = ((...args: Parameters<typeof mount>) => {
    const w = mount(...args)
    mounted.push(w)
    return w
  }) as typeof mount
  // The real Transition waits for animation frames between its steps; the
  // fake clock runs them without waiting.
  const settle = async () => {
    for (let i = 0; i < 10; i++) {
      await vi.advanceTimersByTimeAsync(20)
      await flushPromises()
    }
  }
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    for (const w of mounted.splice(0)) w.unmount()
    document.body.innerHTML = ''
  })

  it('asks first and confirms on the second press', async () => {
    const w = mountIt(ConfirmButton, { props: { label: 'Remove aiko' } })
    await w.get('button.ask').trigger('click')
    expect(w.emitted('confirm')).toBeUndefined()
    await w.get('button.confirm').trigger('click')
    expect(w.emitted('confirm')).toHaveLength(1)
    expect(w.find('button.confirm').exists()).toBe(false)
  })

  // With the real Transition, the next button comes in only after the
  // last one has left; focus has to follow it there.
  it('moves focus to the confirm step and back to Remove', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame'] })
    const w = mountIt(ConfirmButton, {
      props: { label: 'Remove aiko' },
      attachTo: document.body,
      global: { stubs: { transition: false } },
    })
    const ask = w.get('button.ask').element as HTMLButtonElement
    ask.focus()
    await w.get('button.ask').trigger('click')
    await settle()
    expect(w.find('button.confirm').exists()).toBe(true)
    expect(document.activeElement).toBe(w.get('button.confirm').element)
    await w.get('button.cancel').trigger('click')
    await settle()
    expect(document.activeElement).toBe(w.get('button.ask').element)
  })

  // A failed removal leaves the row; focus returns to its Remove button
  // once the button is enabled again.
  it('gives focus back to Remove when a pending removal ends', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame'] })
    const w = mountIt(ConfirmButton, {
      props: { label: 'Remove aiko' },
      attachTo: document.body,
      global: { stubs: { transition: false } },
    })
    await w.get('button.ask').trigger('click')
    await settle()
    await w.get('button.confirm').trigger('click')
    await w.setProps({ pending: true })
    await settle()
    expect(w.get('button.ask').attributes('disabled')).toBeDefined()
    expect(document.activeElement).toBe(document.body)
    await w.setProps({ pending: false })
    await flushPromises()
    expect(document.activeElement).toBe(w.get('button.ask').element)
  })

  it('leaves focus alone when something else made it pending', async () => {
    const w = mountIt(ConfirmButton, { props: { label: 'Remove aiko' }, attachTo: document.body })
    await w.setProps({ pending: true })
    await w.setProps({ pending: false })
    await flushPromises()
    expect(document.activeElement).toBe(document.body)
  })

  it('takes no focus when it first shows', () => {
    const spy = vi.spyOn(HTMLElement.prototype, 'focus')
    mountIt(ConfirmButton, { props: { label: 'Remove aiko' }, attachTo: document.body, global: { stubs: { transition: false } } })
    expect(spy).not.toHaveBeenCalled()
  })

  it('goes back on cancel and on Escape', async () => {
    const w = mountIt(ConfirmButton, { props: { label: 'Remove aiko' } })
    await w.get('button.ask').trigger('click')
    await w.get('button.cancel').trigger('click')
    expect(w.find('button.ask').exists()).toBe(true)
    await w.get('button.ask').trigger('click')
    const esc = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    w.get('button.confirm').element.dispatchEvent(esc)
    await w.vm.$nextTick()
    expect(w.find('button.ask').exists()).toBe(true)
    expect(w.emitted('confirm')).toBeUndefined()
    // Only the confirm step goes: a dialog around it does not take the Esc.
    expect(esc.defaultPrevented).toBe(true)
    const later = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    w.get('button.ask').element.dispatchEvent(later)
    expect(later.defaultPrevented).toBe(false)
  })

  it('does nothing while disabled', async () => {
    const w = mountIt(ConfirmButton, { props: { label: 'Remove root', disabled: true, describedby: 'why' } })
    const ask = w.get('button.ask')
    expect(ask.attributes('disabled')).toBeDefined()
    expect(ask.attributes('aria-describedby')).toBe('why')
    // trigger() skips disabled elements, so lift the attribute to reach the guard.
    ask.element.removeAttribute('disabled')
    await ask.trigger('click')
    expect(w.find('button.confirm').exists()).toBe(false)
  })

  it('does not confirm while pending', async () => {
    const w = mountIt(ConfirmButton, { props: { label: 'Remove aiko' } })
    await w.get('button.ask').trigger('click')
    await w.setProps({ pending: true })
    const confirm = w.get('button.confirm')
    confirm.element.removeAttribute('disabled')
    await confirm.trigger('click')
    expect(w.emitted('confirm')).toBeUndefined()
  })

  it('takes other words for the two steps', async () => {
    const w = mountIt(ConfirmButton, {
      props: { label: 'Revoke the token laptop', action: 'Revoke', confirmText: 'Revoke for good' },
    })
    expect(w.get('button.ask').text()).toBe('Revoke')
    await w.get('button.ask').trigger('click')
    expect(w.get('button.confirm').text()).toBe('Revoke for good')
  })

  it('confirms in red unless told otherwise', async () => {
    const red = mountIt(ConfirmButton, { props: { label: 'Remove aiko' } })
    await red.get('button.ask').trigger('click')
    expect(red.get('button.confirm').classes()).toContain('variant-danger')
    const plain = mountIt(ConfirmButton, { props: { label: 'Restore this version: version 2', confirmVariant: 'primary' } })
    await plain.get('button.ask').trigger('click')
    expect(plain.get('button.confirm').classes()).toContain('variant-primary')
  })
})
