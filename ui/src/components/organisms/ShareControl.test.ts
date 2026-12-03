import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { sampleGroups, sampleLinks } from '../../test/fake-deck-api'
import { apiError, json, mockFetch } from '../../test/fetch'
import ShareControl from './ShareControl.vue'

const id = '3f9c2a1b7d4e5a60'
const base = `/api/decks/${id}`
const newLink = {
  id: 7,
  version: 3,
  createdAt: '2026-12-01T10:00:00Z',
  expiresAt: '2026-12-08T10:00:00Z',
  url: 'http://localhost:8080/s/tok-7',
}

function routes(extra: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    'GET /api/me/groups': () => json(200, { groups: sampleGroups }),
    [`GET ${base}/links`]: () => json(200, { links: sampleLinks }),
    ...extra,
  })
}

async function opened(versions: { version: number; latestVersion?: number } = { version: 3 }) {
  const control = mount(ShareControl, {
    props: { deckId: id, visibility: { level: 'private', groups: [] }, ...versions },
    attachTo: document.body,
  })
  expect(control.find('.panel').exists()).toBe(false)
  await control.get('button.share-open').trigger('click')
  await flushPromises()
  return control
}

describe('ShareControl', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    delete (document as { execCommand?: unknown }).execCommand
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('opens with the visibility, the groups and the live links', async () => {
    const calls = routes()
    const control = await opened()
    expect(control.get('dialog').attributes('open')).toBeDefined()
    expect(control.get('button.share-open').attributes('aria-expanded')).toBe('true')
    expect(control.get('h2').text()).toBe('Share this deck')
    expect(control.get<HTMLInputElement>('input[value="private"]').element.checked).toBe(true)
    expect(control.findAll('li.row')).toHaveLength(2)
    expect(calls.map((c) => `${c.method} ${c.path}`).sort()).toEqual([`GET ${base}/links`, 'GET /api/me/groups'])
  })

  it('saves a new visibility through the API', async () => {
    const calls = routes({
      [`PUT ${base}/visibility`]: () => json(200, { level: 'groups', groups: [sampleGroups[1]] }),
    })
    const control = await opened()
    await control.get('input[value="groups"]').setValue(true)
    await control.findAll('fieldset.groups input[type="checkbox"]')[1]!.setValue(true)
    await control.get('form.visibility-picker').trigger('submit')
    await flushPromises()
    const put = calls.find((c) => c.method === 'PUT')!
    expect(JSON.parse(put.init.body as string)).toEqual({ level: 'groups', groups: [2] })
    expect(control.get('.visibility-picker [role="status"]').text()).toBe('Saved.')
    expect(control.get('label.chosen .name').text()).toBe('Groups Now')
    expect(control.emitted('update:visibility')).toEqual([[{ level: 'groups', groups: [sampleGroups[1]] }]])
  })

  it('says why a visibility is refused', async () => {
    routes({ [`PUT ${base}/visibility`]: () => apiError(400, 'invalid_groups') })
    const control = await opened()
    await control.get('input[value="groups"]').setValue(true)
    await control.findAll('fieldset.groups input[type="checkbox"]')[0]!.setValue(true)
    await control.get('form.visibility-picker').trigger('submit')
    await flushPromises()
    expect(control.get('.visibility-picker [role="alert"]').text()).toBe(
      'Choose at least one group you are a member of.',
    )
  })

  it('creates a link with the chosen expiry, shows it once and copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const calls = routes({ [`POST ${base}/links`]: () => json(201, newLink) })
    const control = await opened()
    const pin = control.get<HTMLSelectElement>('.pin select')
    expect(pin.element.value).toBe('version')
    expect(pin.findAll('option').map((o) => o.text())).toEqual(['This version (3)', 'Always the latest'])
    const expiry = control.get<HTMLSelectElement>('.expiry select')
    expect(expiry.element.value).toBe('604800')
    expect(expiry.findAll('option').map((o) => o.text())).toEqual(['1 hour', '1 day', '7 days', '30 days', '90 days'])
    await expiry.setValue('86400')
    await control.get('form.create').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST')!
    expect(JSON.parse(post.init.body as string)).toEqual({ expiresIn: 86400, version: 3 })
    const field = control.get<HTMLInputElement>('.callout input')
    expect(field.element.value).toBe(newLink.url)
    expect(field.attributes('readonly')).toBeDefined()
    expect(document.activeElement).toBe(control.get('button.copy').element)
    expect(control.findAll('li.row')).toHaveLength(3)
    await control.get('button.copy').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(newLink.url)
    expect(control.get('.callout [role="status"]').text()).toBe('Copied')
  })

  it('makes a link that follows the latest version, and lists it as such', async () => {
    const calls = routes({ [`POST ${base}/links`]: () => json(201, { ...newLink, version: 'latest' }) })
    const control = await opened()
    await control.get('.pin select').setValue('latest')
    await control.get('form.create').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST')!
    expect(JSON.parse(post.init.body as string)).toEqual({ expiresIn: 604800, version: 'latest' })
    expect(control.findAll('li.row .kind').map((k) => k.text())).toEqual(['Latest version', 'Version 2', 'Latest version'])
  })

  it('pins a link made on an older version to that version, and names the latest', async () => {
    const calls = routes({ [`POST ${base}/links`]: () => json(201, { ...newLink, version: 2 }) })
    const control = await opened({ version: 2, latestVersion: 3 })
    const pin = control.get<HTMLSelectElement>('.pin select')
    expect(pin.element.value).toBe('version')
    expect(pin.findAll('option').map((o) => o.text())).toEqual(['This version (2)', 'Always the latest (now 3)'])
    await control.get('form.create').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST')!
    expect(JSON.parse(post.init.body as string)).toEqual({ expiresIn: 604800, version: 2 })
    expect(control.get('li.row .kind').text()).toBe('Version 2')
  })

  it('selects the link to copy by hand when there is no clipboard', async () => {
    vi.stubGlobal('navigator', {})
    routes({ [`POST ${base}/links`]: () => json(201, newLink) })
    const control = await opened()
    await control.get('form.create').trigger('submit')
    await flushPromises()
    await control.get('button.copy').trigger('click')
    await flushPromises()
    const field = control.get<HTMLInputElement>('.callout input').element
    expect(document.activeElement).toBe(field)
    expect([field.selectionStart, field.selectionEnd]).toEqual([0, newLink.url.length])
    expect(control.get('.callout [role="status"]').text()).toBe(
      'The link is selected. Press Ctrl+C (⌘C on a Mac) to copy it.',
    )
  })

  it('falls back to the legacy copy when it works', async () => {
    vi.stubGlobal('navigator', { clipboard: { writeText: vi.fn().mockRejectedValue(new Error('denied')) } })
    const execCommand = vi.fn().mockReturnValue(true)
    ;(document as { execCommand?: unknown }).execCommand = execCommand
    routes({ [`POST ${base}/links`]: () => json(201, newLink) })
    const control = await opened()
    await control.get('form.create').trigger('submit')
    await flushPromises()
    await control.get('button.copy').trigger('click')
    await flushPromises()
    expect(execCommand).toHaveBeenCalledWith('copy')
    expect(control.get('.callout [role="status"]').text()).toBe('Copied')
  })

  it('says why a link is refused', async () => {
    routes({ [`POST ${base}/links`]: () => apiError(400, 'invalid_expiry') })
    const control = await opened()
    await control.get('form.create').trigger('submit')
    await flushPromises()
    expect(control.get('[role="alert"]').text()).toBe('A link lasts from 1 hour to 90 days.')
    expect(control.find('.callout').exists()).toBe(false)
  })

  it('revokes a link through the API after asking', async () => {
    const calls = routes({ [`DELETE ${base}/links/2`]: () => new Response(null, { status: 204 }) })
    const control = await opened()
    await control.findAll('li.row')[0]!.get('button.ask').trigger('click')
    await flushPromises()
    await control.get('button.confirm').trigger('click')
    await flushPromises()
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual([`${base}/links/2`])
    expect(control.findAll('li.row')).toHaveLength(1)
    expect(control.get('.section [role="status"]').text()).toBe('Revoked the link. It no longer opens the deck.')
  })

  it('reloads the links when one is already gone', async () => {
    let gone = false
    const calls = routes({
      [`GET ${base}/links`]: () => json(200, { links: gone ? sampleLinks.slice(1) : sampleLinks }),
      [`DELETE ${base}/links/2`]: () => ((gone = true), apiError(404, 'not_found')),
    })
    const control = await opened()
    await control.findAll('li.row')[0]!.get('button.ask').trigger('click')
    await flushPromises()
    await control.get('button.confirm').trigger('click')
    await flushPromises()
    expect(control.get('[role="alert"]').text()).toBe('Something went wrong. Try again.')
    expect(calls.filter((c) => c.path === `${base}/links`)).toHaveLength(2)
    expect(control.findAll('li.row')).toHaveLength(1)
  })

  it('offers a retry when the links do not load', async () => {
    let fail = true
    routes({ [`GET ${base}/links`]: () => (fail ? apiError(500, 'internal') : json(200, { links: [] })) })
    const control = await opened()
    expect(control.get('.failed [role="alert"]').text()).toBe('Could not load the links.')
    fail = false
    await control.get('button.retry').trigger('click')
    await flushPromises()
    expect(control.get('.share-link-list').text()).toBe('No active links.')
  })

  it('forgets the new link when it closes, and gives focus back to Share', async () => {
    routes({ [`POST ${base}/links`]: () => json(201, newLink) })
    const control = await opened()
    await control.get('form.create').trigger('submit')
    await flushPromises()
    await control.get('button.close').trigger('click')
    await flushPromises()
    expect(control.get('dialog').attributes('open')).toBeUndefined()
    expect(control.find('.panel').exists()).toBe(false)
    expect(document.activeElement).toBe(control.get('button.share-open').element)
    await control.get('button.share-open').trigger('click')
    await flushPromises()
    expect(control.find('.callout').exists()).toBe(false)
  })

  it('closes on a click on the backdrop, not on a press that ends there', async () => {
    routes()
    const control = await opened()
    const dialog = control.get('dialog')
    await control.get('.panel').trigger('pointerdown')
    await dialog.trigger('pointerup')
    await dialog.trigger('click')
    expect(control.find('.panel').exists()).toBe(true)
    await dialog.trigger('pointerdown')
    await control.get('.panel').trigger('pointerup')
    await dialog.trigger('click')
    expect(control.find('.panel').exists()).toBe(true)
    await dialog.trigger('pointerdown')
    await dialog.trigger('pointerup')
    await dialog.trigger('click')
    expect(control.find('.panel').exists()).toBe(false)
  })

  it('applies a link made while the list was loading to the list', async () => {
    let answer: (r: Response) => void = () => {}
    routes({
      [`GET ${base}/links`]: () => new Promise<Response>((resolve) => (answer = resolve)),
      [`POST ${base}/links`]: () => json(201, newLink),
    })
    const control = await opened()
    await control.get('form.create').trigger('submit')
    await flushPromises()
    expect(control.get('.callout input').element).toHaveProperty('value', newLink.url)
    answer(json(200, { links: sampleLinks }))
    await flushPromises()
    expect(control.findAll('li.row time.expires').map((t) => t.attributes('datetime'))).toEqual([
      newLink.expiresAt,
      ...sampleLinks.map((l) => l.expiresAt),
    ])
  })

  it('asks for the list again after a link is made when it had failed to load', async () => {
    let n = 0
    const { url: _, ...listed } = newLink
    routes({
      [`GET ${base}/links`]: () => (++n === 1 ? apiError(500, 'internal') : json(200, { links: [listed, ...sampleLinks] })),
      [`POST ${base}/links`]: () => json(201, newLink),
    })
    const control = await opened()
    expect(control.get('.failed [role="alert"]').text()).toBe('Could not load the links.')
    await control.get('form.create').trigger('submit')
    await flushPromises()
    expect(n).toBe(2)
    expect(control.findAll('li.row time.expires').map((t) => t.attributes('datetime'))).toEqual([
      newLink.expiresAt,
      ...sampleLinks.map((l) => l.expiresAt),
    ])
  })

  it('keeps a link revoked while the list was loading out of the list', async () => {
    let answerList: (r: Response) => void = () => {}
    let answerSecond: (r: Response) => void = () => {}
    let n = 0
    routes({
      [`GET ${base}/links`]: () =>
        ++n === 1 ? json(200, { links: sampleLinks }) : new Promise<Response>((resolve) => (answerList = resolve)),
      // Link 2 is already gone: its 404 asks for the list again.
      [`DELETE ${base}/links/2`]: () => apiError(404, 'not_found'),
      [`DELETE ${base}/links/1`]: () => new Promise<Response>((resolve) => (answerSecond = resolve)),
    })
    const control = await opened()
    const [first, second] = control.findAll('li.row')
    await second!.get('button.ask').trigger('click')
    await flushPromises()
    await second!.get('button.confirm').trigger('click')
    await first!.get('button.ask').trigger('click')
    await flushPromises()
    await first!.get('button.confirm').trigger('click')
    await flushPromises()
    expect(n).toBe(2)
    answerSecond(new Response(null, { status: 204 }))
    await flushPromises()
    // The list asked for before link 1 was revoked still has it.
    answerList(json(200, { links: sampleLinks.slice(1) }))
    await flushPromises()
    expect(control.findAll('li.row')).toHaveLength(0)
    expect(control.get('.share-link-list').text()).toBe('No active links.')
  })

  it('does not show a link created in an earlier opening', async () => {
    let answer!: (r: Response) => void
    routes({ [`POST ${base}/links`]: () => new Promise<Response>((r) => (answer = r)) })
    const control = await opened()
    await control.get('form.create').trigger('submit')
    await control.get('button.close').trigger('click')
    await control.get('button.share-open').trigger('click')
    await flushPromises()
    answer(json(201, newLink))
    await flushPromises()
    expect(control.find('.callout input').exists()).toBe(false)
    expect(control.findAll('li.row')).toHaveLength(3)
  })

  it('does not report a revoke of an earlier opening', async () => {
    let answer!: (r: Response) => void
    routes({ [`DELETE ${base}/links/2`]: () => new Promise<Response>((r) => (answer = r)) })
    const control = await opened()
    await control.findAll('li.row')[0]!.get('button.ask').trigger('click')
    await flushPromises()
    await control.get('button.confirm').trigger('click')
    await control.get('button.close').trigger('click')
    await control.get('button.share-open').trigger('click')
    await flushPromises()
    answer(new Response(null, { status: 204 }))
    await flushPromises()
    expect(control.text()).not.toContain('Revoked the link')
    expect(control.findAll('li.row')).toHaveLength(1)
  })

  it('shows no links of an earlier opening while the list loads again', async () => {
    let n = 0
    routes({
      [`GET ${base}/links`]: () => (++n === 1 ? json(200, { links: sampleLinks }) : new Promise<Response>(() => {})),
    })
    const control = await opened()
    await control.get('button.close').trigger('click')
    await control.get('button.share-open').trigger('click')
    await flushPromises()
    expect(control.get('.section [role="status"]').text()).toBe('Loading links…')
    expect(control.findAll('li.row')).toHaveLength(0)
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    routes()
    const control = await opened()
    expect(control.get('button.share-open').text()).toBe('共有')
    expect(control.get('h2').text()).toBe('この資料を共有')
    expect(control.get('button.create-link').text()).toBe('リンクを作る')
    expect(control.findAll('.expiry option').map((o) => o.text())).toEqual(['1 時間', '1 日', '7 日', '30 日', '90 日'])
    expect(control.findAll('.pin option').map((o) => o.text())).toEqual(['この版 (3)', 'いつも最新の版'])
    expect(control.get('label[for$="-pin"]').text()).toBe('リンクで見せる版')
  })
})
