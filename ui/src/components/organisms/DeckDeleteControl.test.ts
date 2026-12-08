import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiError, mockFetch } from '../../test/fetch'
import DeckDeleteControl from './DeckDeleteControl.vue'

const id = '3f9c2a1b7d4e5a60'
const path = `DELETE /api/decks/${id}`
const title = 'Q4 proposal for the retail team'

function mounted() {
  return mount(DeckDeleteControl, { props: { deckId: id, title }, attachTo: document.body })
}

async function opened() {
  const control = mounted()
  expect(control.get('dialog').attributes('open')).toBeUndefined()
  await control.get('button.delete-open').trigger('click')
  return control
}

const noContent = () => new Response(null, { status: 204 })

describe('DeckDeleteControl', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('opens a dialog that names the deck, with focus on Cancel', async () => {
    const calls = mockFetch({})
    const control = await opened()
    const dialog = control.get('dialog')
    expect(dialog.attributes('open')).toBeDefined()
    expect(control.get('button.delete-open').attributes('aria-expanded')).toBe('true')
    const heading = control.get('h2')
    expect(heading.text()).toBe(`Delete “${title}”?`)
    expect(dialog.attributes('aria-labelledby')).toBe(heading.attributes('id'))
    expect(control.get('.warning').text()).toContain('share link')
    expect(document.activeElement).toBe(control.get('button.delete-cancel').element)
    expect(control.get('button.delete-confirm').classes()).toContain('variant-danger')
    expect(control.get('button.delete-open').classes()).toContain('variant-secondary')
    expect(calls).toEqual([])
  })

  it('closes on Cancel without a request, and gives focus back to the opener', async () => {
    const calls = mockFetch({})
    const control = await opened()
    await control.get('button.delete-cancel').trigger('click')
    expect(control.get('dialog').attributes('open')).toBeUndefined()
    expect(control.get('button.delete-open').attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(control.get('button.delete-open').element)
    expect(calls).toEqual([])
    expect(control.emitted('deleted')).toBeUndefined()
  })

  it('closes on a click on the backdrop, not on a press that ends there', async () => {
    mockFetch({})
    const control = await opened()
    const dialog = control.get('dialog')
    await control.get('.panel').trigger('pointerdown')
    await dialog.trigger('pointerup')
    await dialog.trigger('click')
    expect(dialog.attributes('open')).toBeDefined()
    await dialog.trigger('pointerdown')
    await dialog.trigger('pointerup')
    await dialog.trigger('click')
    expect(dialog.attributes('open')).toBeUndefined()
  })

  it('sends one DELETE and says the deck is deleted on 204', async () => {
    const calls = mockFetch({ [path]: noContent })
    const control = await opened()
    await control.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([path])
    expect(calls[0]!.init.body).toBeUndefined()
    expect(control.emitted('deleted')).toEqual([[]])
    expect(control.get('dialog').attributes('open')).toBeUndefined()
    expect(control.find('[role="alert"]').exists()).toBe(false)
  })

  it('counts a deck already gone (404) as deleted', async () => {
    mockFetch({ [path]: () => apiError(404, 'not_found') })
    const control = await opened()
    await control.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(control.emitted('deleted')).toEqual([[]])
    expect(control.find('[role="alert"]').exists()).toBe(false)
  })

  it('disables the buttons and keeps the dialog open while deleting', async () => {
    let answer: (res: Response) => void = () => {}
    const calls = mockFetch({ [path]: () => new Promise<Response>((resolve) => (answer = resolve)) })
    const control = await opened()
    await control.get('button.delete-confirm').trigger('click')
    const confirm = control.get('button.delete-confirm')
    expect(confirm.attributes('disabled')).toBeDefined()
    expect(confirm.text()).toBe('Deleting…')
    expect(control.get('button.delete-open').attributes('disabled')).toBeDefined()
    expect(control.get('button.delete-cancel').attributes('disabled')).toBeDefined()
    await confirm.trigger('click')
    expect(calls).toHaveLength(1)
    const escape = new Event('cancel', { cancelable: true })
    control.get('dialog').element.dispatchEvent(escape)
    expect(escape.defaultPrevented).toBe(true)
    await control.get('dialog').trigger('pointerdown')
    await control.get('dialog').trigger('pointerup')
    await control.get('dialog').trigger('click')
    expect(control.get('dialog').attributes('open')).toBeDefined()
    answer(noContent())
    await flushPromises()
    expect(control.emitted('deleted')).toEqual([[]])
  })

  it.each([
    ['a 500', () => mockFetch({ [path]: () => apiError(500, 'internal') })],
    ['a 403', () => mockFetch({ [path]: () => apiError(403, 'forbidden') })],
    ['a network failure', () => vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))],
  ])('shows the error on %s and deletes nothing', async (_, stub) => {
    stub()
    const control = await opened()
    await control.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(control.get('[role="alert"]').text()).toBe('Could not delete this deck. Try again.')
    expect(control.emitted('deleted')).toBeUndefined()
    expect(control.get('dialog').attributes('open')).toBeDefined()
    const confirm = control.get('button.delete-confirm')
    expect(confirm.attributes('disabled')).toBeUndefined()
    expect(confirm.text()).toBe('Delete for good')
    expect(control.get('button.delete-open').attributes('disabled')).toBeUndefined()
    expect(document.activeElement).toBe(confirm.element)
    // Opened again, it starts without the error.
    await control.get('button.delete-cancel').trigger('click')
    await control.get('button.delete-open').trigger('click')
    expect(control.find('[role="alert"]').exists()).toBe(false)
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ [path]: () => apiError(500, 'internal') })
    const control = await opened()
    expect(control.get('button.delete-open').text()).toBe('資料を削除')
    expect(control.get('h2').text()).toBe(`「${title}」を削除しますか？`)
    expect(control.get('button.delete-cancel').text()).toBe('やめる')
    expect(control.get('button.delete-confirm').text()).toBe('完全に削除する')
    await control.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(control.get('[role="alert"]').text()).toBe('この資料を削除できませんでした。もう一度お試しください。')
  })
})
