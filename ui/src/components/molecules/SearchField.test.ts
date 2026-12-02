import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import SearchField from './SearchField.vue'

// field mounts the box with a v-model, so the clear button follows the text.
function field(modelValue = '', lang = 'en') {
  document.documentElement.lang = lang
  const w = mount(SearchField, {
    attachTo: document.body,
    props: {
      modelValue,
      'onUpdate:modelValue': (v: string) => w.setProps({ modelValue: v }),
    },
  })
  return w
}

describe('SearchField', () => {
  afterEach(() => {
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('is a labelled search box that takes up to 200 characters', () => {
    const input = field().get('input')
    expect(input.attributes('type')).toBe('search')
    expect(input.attributes('aria-label')).toBe('Search decks')
    expect(input.attributes('placeholder')).toBe('Search by title, text or tag')
    expect(input.attributes('maxlength')).toBe('200')
  })

  it('is labelled in Japanese', () => {
    const input = field('', 'ja').get('input')
    expect(input.attributes('aria-label')).toBe('資料を検索')
    expect(input.attributes('placeholder')).toBe('タイトル・本文・タグで検索')
  })

  it('updates the model as you type', async () => {
    const w = field()
    await w.get('input').setValue('q4 plan')
    expect(w.emitted('update:modelValue')).toEqual([['q4 plan']])
  })

  it('emits submit on Enter, but not while an IME is composing', async () => {
    const w = field('導入')
    const input = w.get('input')
    input.element.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', isComposing: true, bubbles: true }))
    expect(w.emitted('submit')).toBeUndefined()
    await input.trigger('keydown', { key: 'Enter' })
    expect(w.emitted('submit')).toEqual([['導入']])
  })

  it('emits next on ArrowDown', async () => {
    const w = field()
    await w.get('input').trigger('keydown', { key: 'ArrowDown' })
    expect(w.emitted('next')).toEqual([[]])
    expect(w.emitted('submit')).toBeUndefined()
  })

  it('leaves ArrowDown to the IME while it is composing', () => {
    const w = field('どうにゅう')
    const e = new KeyboardEvent('keydown', { key: 'ArrowDown', isComposing: true, bubbles: true, cancelable: true })
    w.get('input').element.dispatchEvent(e)
    expect(w.emitted('next')).toBeUndefined()
    expect(e.defaultPrevented).toBe(false)
  })

  it('shows the clear button only with text, and clearing keeps focus in the box', async () => {
    expect(field().find('button.clear').exists()).toBe(false)
    // The box keeps room on its right for the button only while it shows.
    expect(field().classes()).not.toContain('has-clear')
    document.body.innerHTML = ''
    const w = field('retail')
    const clear = w.get('button.clear')
    expect(w.classes()).toContain('has-clear')
    expect(clear.attributes('aria-label')).toBe('Clear the search')
    await clear.trigger('click')
    expect(w.emitted('update:modelValue')).toEqual([['']])
    expect(w.emitted('clear')).toEqual([[]])
    await nextTick()
    expect(w.find('button.clear').exists()).toBe(false)
    expect(w.classes()).not.toContain('has-clear')
    expect(document.activeElement).toBe(w.get('input').element)
  })

  it('focuses the box from focus()', () => {
    const w = field()
    ;(w.vm as unknown as { focus(): void }).focus()
    expect(document.activeElement).toBe(w.get('input').element)
  })
})
