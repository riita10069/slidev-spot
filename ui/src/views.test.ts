import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from './App.vue'
import { api } from './api/client'
import { createAppRouter } from './router'
import { currentUser } from './session'
import { sampleDecks } from './test/fake-deck-api'
import { apiError, json, mockFetch, type Call } from './test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }
const deck = sampleDecks[0]!
const path = `/api/decks/${deck.id}`
const frameUrl = 'http://127.0.0.1:3001/?spot_grant=g'

// The deck as GET /api/decks/{id} answers it, with a new view key each time.
function decks() {
  let n = 0
  return () => json(200, { ...deck, frameUrl, viewKey: `key-${++n}` })
}

const shared = {
  title: 'Cache invalidation design review',
  tags: ['engineering'],
  updatedAt: '2026-12-01T10:00:00Z',
  expiresAt: '2026-12-08T10:00:00Z',
  frameUrl,
  viewKey: 'shared-key',
}

function mock(routes: Parameters<typeof mockFetch>[0]) {
  return mockFetch({
    [`GET ${path}/versions`]: () => json(200, { versions: [] }),
    'POST /api/views': () => new Response(null, { status: 204 }),
    ...routes,
  })
}

// The bodies of the views posted, in order.
function views(calls: Call[]) {
  return calls.filter((c) => c.method === 'POST' && c.path === '/api/views').map((c) => JSON.parse(String(c.init.body)))
}

async function open(to: string) {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] }, attachTo: document.body })
  await router.push(to)
  await flushPromises()
  return { router, app }
}

describe('view recording', () => {
  beforeEach(() => {
    currentUser.value = null
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('records one view of the deck by its key alone, outliving the page', async () => {
    const calls = mock({ 'GET /api/me': () => json(200, aiko), [`GET ${path}`]: decks() })
    const { app } = await open(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe(frameUrl)
    expect(views(calls)).toEqual([{ key: 'key-1' }])
    const post = calls.find((c) => c.path === '/api/views')!
    expect(post.init.body).toBe('{"key":"key-1"}')
    expect(post.init.keepalive).toBe(true)
    expect(post.init.headers).toEqual({ 'Content-Type': 'application/json' })
  })

  it('records the deck opened at a page as one view with no page, and another page as another view', async () => {
    const calls = mock({ 'GET /api/me': () => json(200, aiko), [`GET ${path}`]: decks() })
    const { router, app } = await open(`/decks/${deck.id}/3`)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/3?spot_grant=g#/3')
    await router.push(`/decks/${deck.id}/0`)
    await flushPromises()
    expect(views(calls)).toEqual([{ key: 'key-1' }, { key: 'key-2' }])
  })

  it('counts each load as a new view, with its own key', async () => {
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      [`GET ${path}`]: decks(),
    })
    const { router } = await open(`/decks/${deck.id}`)
    await router.push('/')
    await flushPromises()
    await router.push(`/decks/${deck.id}`)
    await flushPromises()
    expect(views(calls).map((v) => v.key)).toEqual(['key-1', 'key-2'])
  })

  it('records the owner\'s own views of an old version too', async () => {
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/2`]: () => json(200, { ...deck, version: 2, latestVersion: 3, frameUrl, viewKey: 'v2' }),
    })
    const { app } = await open(`/decks/${deck.id}/versions/2`)
    expect(app.find('.old-version').exists()).toBe(true)
    expect(views(calls)).toEqual([{ key: 'v2' }])
  })

  it('records nothing when the deck comes without a view key, or does not open', async () => {
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl }),
      'GET /api/decks/nope': () => apiError(404, 'not_found'),
      'GET /api/decks/nope/versions': () => apiError(404, 'not_found'),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    expect(app.find('iframe').exists()).toBe(true)
    await router.push('/decks/nope')
    await flushPromises()
    expect(views(calls)).toEqual([])
  })

  it('shows the deck signed out while recording is refused, and never sends the viewer to sign in', async () => {
    const calls = mock({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      [`GET ${path}`]: () => json(200, { ...deck, owner: false, frameUrl, viewKey: 'k' }),
      'POST /api/views': () => apiError(401, 'unauthenticated'),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    await flushPromises()
    expect(views(calls)).toEqual([{ key: 'k' }])
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe(frameUrl)
  })

  it.each([
    ['a server error', () => apiError(500, 'internal')],
    ['a network error', () => Promise.reject(new TypeError('Failed to fetch'))],
    ['an answer that never comes', () => new Promise<Response>(() => {})],
  ])('shows the deck through %s on recording', async (_, answer) => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {})
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: decks(),
      'POST /api/views': answer,
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    await flushPromises()
    expect(views(calls)).toHaveLength(1)
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    expect(app.get('h1').text()).toBe(deck.title)
    expect(app.get('iframe').attributes('src')).toBe(frameUrl)
    expect(errors).not.toHaveBeenCalled()
    errors.mockRestore()
  })

  it('reads the answer to its end, so leaving the page cuts no request off', async () => {
    // A 204 has no body, so bodyUsed stays false; the answer is read all
    // the same.
    const answer = new Response(null, { status: 204 })
    const read = vi.spyOn(answer, 'arrayBuffer')
    vi.stubGlobal('fetch', vi.fn(async () => answer))
    api.recordView('k')
    await flushPromises()
    expect(read).toHaveBeenCalledOnce()
    await expect(read.mock.results[0]!.value).resolves.toHaveProperty('byteLength', 0)
  })

  it('drops the view when there is no fetch to send it with', () => {
    vi.stubGlobal('fetch', () => {
      throw new TypeError('no fetch')
    })
    expect(() => api.recordView('k')).not.toThrow()
  })

  it('records one view of a shared deck, signed out, without sending anyone to sign in', async () => {
    const calls = mock({
      'GET /api/shared/tok-1': () => json(200, shared),
      'POST /api/views': () => apiError(401, 'unauthenticated'),
    })
    const { router, app } = await open('/s/tok-1')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/s/tok-1')
    expect(app.get('iframe').attributes('src')).toBe(frameUrl)
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['GET /api/shared/tok-1', 'POST /api/views'])
    expect(views(calls)).toEqual([{ key: 'shared-key' }])
  })

  it('records a new view each time the shared deck is opened again', async () => {
    let n = 0
    const calls = mock({ 'GET /api/shared/tok-1': () => json(200, { ...shared, viewKey: `s${++n}` }) })
    const { router } = await open('/s/tok-1')
    await router.push('/s/tok-2')
    await flushPromises()
    await router.push('/s/tok-1')
    await flushPromises()
    expect(views(calls).map((v) => v.key)).toEqual(['s1', 's2'])
  })
})
