import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import DeckPage from './DeckPage.vue'
import { currentUser } from '../session'
import { sampleDecks } from '../test/fake-deck-api'
import { apiError, json, mockFetch } from '../test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }
const deck = sampleDecks[0]!
const path = `/api/decks/${deck.id}`

async function open(to: string) {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] }, attachTo: document.body })
  await router.push(to)
  await flushPromises()
  return { router, app }
}

describe('DeckPage', () => {
  beforeEach(() => {
    currentUser.value = null
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('links each of the deck\'s tags to Home with that tag', async () => {
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=one' }),
      'GET /api/decks?tag=q4': () => json(200, { decks: [deck] }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    const tags = app.findAll('.tag-list a.tag')
    expect(tags.map((a) => [a.text(), a.attributes('href')])).toEqual([
      ['sales', '/?tag=sales'],
      ['q4', '/?tag=q4'],
    ])
    expect(app.find('a.tag[aria-current]').exists()).toBe(false)
    await tags[1]!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?tag=q4')
    expect(app.get('.filter h2').text()).toBe('Tagged q4')
  })

  it('frames the deck with its title and a link home', async () => {
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=one' }),
    })
    const { app } = await open(`/decks/${deck.id}`)
    expect(app.get('h1').text()).toBe(deck.title)
    // The title shares the row above the deck with Full screen, so the deck gets the height.
    expect(app.find('.deck-frame .top h1').exists()).toBe(true)
    expect(app.find('.deck-frame .top .full-screen').exists()).toBe(true)
    expect(app.get('a.back').attributes('href')).toBe('/')
    const iframe = app.get('iframe')
    expect(iframe.attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=one')
    expect(iframe.attributes('title')).toBe(deck.title)
    expect(iframe.attributes('sandbox')).toBe('allow-scripts allow-same-origin')
    expect(iframe.attributes('allow')).toBe('fullscreen; screen-wake-lock')
    await iframe.trigger('load')
    expect(document.activeElement).toBe(iframe.element)
  })

  it('asks for a fresh frame URL on every visit', async () => {
    let n = 0
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: `http://127.0.0.1:3001/?spot_grant=${++n}` }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=1')
    await router.push('/')
    await flushPromises()
    await router.push(`/decks/${deck.id}`)
    await flushPromises()
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=2')
    expect(calls.filter((c) => c.path === path)).toHaveLength(2)
  })

  it('opens the deck at the page in the path, for either Slidev router mode, keeping the grant', async () => {
    const grants = ['one', 'two']
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: `http://127.0.0.1:3001/?spot_grant=${grants.shift()}` }),
    })
    const { router, app } = await open(`/decks/${deck.id}/3`)
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}/3`)
    expect(app.get('h1').text()).toBe(deck.title)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/3?spot_grant=one#/3')
    // Another page of the same deck is another visit, with a fresh grant.
    await router.push(`/decks/${deck.id}/12`)
    await flushPromises()
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/12?spot_grant=two#/12')
    expect(calls.map((c) => c.path)).toEqual(['/api/me', path, '/api/me', path])
  })

  it('treats page 0 or a page that is not a number as no page', async () => {
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=one' }),
    })
    const { app } = await open(`/decks/${deck.id}/0`)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=one')
    const router = createAppRouter(createMemoryHistory())
    for (const page of ['two', '-1', '1.5', '']) {
      const one = mount(DeckPage, { props: { id: deck.id, page }, global: { plugins: [router] } })
      await flushPromises()
      expect(one.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=one')
      one.unmount()
    }
  })

  it('shows only the deck of a public deck signed out: no user menu, way back, Share or tags to Home', async () => {
    const calls = mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      // Signed out, the server says owner false.
      [`GET ${path}`]: () => json(200, { ...deck, owner: false, frameUrl: 'http://127.0.0.1:3001/?spot_grant=one' }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    expect(app.find('.brand').exists()).toBe(true)
    expect(app.get('h1').text()).toBe(deck.title)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=one')
    expect(app.findAll('.tag-list .tag').map((t) => t.text())).toEqual(['sales', 'q4'])
    expect(app.find('.tag-list a').exists()).toBe(false)
    expect(app.find('.user-menu').exists()).toBe(false)
    expect(app.find('a.back').exists()).toBe(false)
    expect(app.find('button.share-open').exists()).toBe(false)
    expect(calls.map((c) => c.path)).toEqual(['/api/me', path])
  })

  it('says so when the deck is not found', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks/nope': () => apiError(404, 'not_found') })
    const { app } = await open('/decks/nope')
    expect(app.get('h1').text()).toBe('Deck not found')
    expect(app.find('iframe').exists()).toBe(false)
    expect(app.find('button.retry').exists()).toBe(false)
    expect(app.get('a.back').text()).toBe('All decks')
  })

  it('offers a retry when opening fails', async () => {
    let fail = true
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () =>
        fail ? apiError(500, 'internal') : json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=g' }),
    })
    const { app } = await open(`/decks/${deck.id}`)
    expect(app.get('[role="alert"]').text()).toBe('Could not open this deck.')
    expect(app.find('iframe').exists()).toBe(false)
    fail = false
    await app.get('button.retry').trigger('click')
    await flushPromises()
    expect(app.find('[role="alert"]').exists()).toBe(false)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=g')
  })

  it('shows only the newest deck when the id changes during a load', async () => {
    const other = sampleDecks[1]!
    let answerFirst: (r: Response) => void = () => {}
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => new Promise<Response>((resolve) => (answerFirst = resolve)),
      [`GET /api/decks/${other.id}`]: () => json(200, { ...other, frameUrl: 'http://127.0.0.1:3001/?spot_grant=b' }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    expect(app.get('[role="status"]').text()).toBe('Opening the deck…')
    await router.push(`/decks/${other.id}`)
    await flushPromises()
    answerFirst(json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=a' }))
    await flushPromises()
    expect(app.get('h1').text()).toBe(other.title)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=b')
  })

  it('shows Share to the deck\'s owner only', async () => {
    const others = sampleDecks[2]!
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=a' }),
      [`GET /api/decks/${others.id}`]: () => json(200, { ...others, frameUrl: 'http://127.0.0.1:3001/?spot_grant=b' }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    expect(app.get('.deck-frame .top button.share-open').text()).toBe('Share')
    await router.push(`/decks/${others.id}`)
    await flushPromises()
    expect(app.get('h1').text()).toBe(others.title)
    expect(app.find('button.share-open').exists()).toBe(false)
    expect(app.find('dialog').exists()).toBe(false)
  })

  it('makes and copies a share link from the deck page: Share, Create link, Copy', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const url = 'http://localhost:8080/s/tok-1'
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=a' }),
      'GET /api/me/groups': () => json(200, { groups: [] }),
      [`GET ${path}/links`]: () => json(200, { links: [] }),
      [`POST ${path}/links`]: () =>
        json(201, { id: 1, createdAt: '2026-12-01T10:00:00Z', expiresAt: '2026-12-08T10:00:00Z', url }),
      [`DELETE ${path}/links/1`]: () => new Response(null, { status: 204 }),
      [`PUT ${path}/visibility`]: () => json(200, { level: 'signed_in', groups: [] }),
    })
    const { app } = await open(`/decks/${deck.id}`)
    await app.get('button.share-open').trigger('click')
    await flushPromises()
    await app.get('button.create-link').trigger('click')
    await flushPromises()
    await app.get('button.copy').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(url)
    expect(JSON.parse(calls.find((c) => c.method === 'POST')!.init.body as string)).toEqual({ expiresIn: 604800 })

    await app.get('li.row button.ask').trigger('click')
    await flushPromises()
    await app.get('li.row button.confirm').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.method === 'DELETE' && c.path === `${path}/links/1`)).toBe(true)
    expect(app.find('.callout').exists()).toBe(false)
    expect(app.get('.share-link-list').text()).toBe('No active links.')

    await app.get('input[value="signed_in"]').setValue(true)
    await app.get('button.save').trigger('click')
    await flushPromises()
    expect(JSON.parse(calls.find((c) => c.method === 'PUT')!.init.body as string)).toEqual({
      level: 'signed_in',
      groups: [],
    })
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks/nope': () => apiError(404, 'not_found') })
    const { app } = await open('/decks/nope')
    expect(app.get('h1').text()).toBe('資料が見つかりません')
    expect(app.get('a.back').text()).toBe('資料の一覧')
  })
})
