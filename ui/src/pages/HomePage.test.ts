import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { sampleDecks } from '../test/fake-deck-api'
import { apiError, json, mockFetch } from '../test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }
const root = { id: 1, username: 'root', role: 'admin' }
const noDecks = () => json(200, { decks: [] })

async function home() {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] } })
  await router.push('/')
  await flushPromises()
  return { router, app }
}

describe('HomePage', () => {
  beforeEach(() => {
    currentUser.value = null
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
  })

  it('shows the product name, the user and the English empty state when there are no decks', async () => {
    document.documentElement.lang = 'en'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.find('header').text()).toContain('slidev-spot')
    expect(app.find('header').text()).toContain('aiko')
    expect(app.find('header').text()).toContain('Sign out')
    expect(app.find('h1').text()).toBe('Decks')
    expect(app.find('h2').text()).toBe('No decks yet')
    expect(app.text()).toContain('publish it with a personal API token')
    expect(app.find('.deck-grid').exists()).toBe(false)
  })

  it('shows a curl publish to this origin, and never npx slidev-spot', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.findAll('code .text').map((c) => c.text())).toEqual([
      'tar -czf dist.tgz -C dist .',
      `curl -H "Authorization: Bearer $TOKEN" -F name=my-deck -F slides=@slides.md -F dist=@dist.tgz ${window.location.origin}/api/decks`,
    ])
    expect(app.html()).not.toContain('npx slidev-spot')
  })

  it('links the empty state to Settings and to the publish API docs', async () => {
    document.documentElement.lang = 'en'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.get('.empty-state a[href="/settings"]').text()).toBe('Create a token in Settings')
    const docs = app.get('.empty-state a.docs-link')
    expect(docs.text()).toBe('How publishing works')
    expect(docs.attributes('href')).toBe('https://github.com/riita10069/slidev-spot#publishing-decks')
    expect(docs.attributes('rel')).toBe('noopener')
  })

  it('shows the Japanese empty state when lang is ja', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.find('header').text()).toContain('ログアウト')
    expect(app.find('h1').text()).toBe('資料')
    expect(app.find('h2').text()).toBe('まだ資料がありません')
    expect(app.text()).toContain('個人の API トークンで置く')
    expect(app.get('.empty-state a[href="/settings"]').text()).toBe('設定でトークンを作る')
    expect(app.get('.empty-state a.docs-link').text()).toBe('置き方の説明')
  })

  it('shows a placeholder, not the empty state, while the decks load', async () => {
    document.documentElement.lang = 'en'
    let answer: (r: Response) => void = () => {}
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => new Promise<Response>((resolve) => (answer = resolve)),
    })
    const { app } = await home()
    expect(app.get('[role="status"]').text()).toBe('Loading your decks…')
    expect(app.find('.empty-state').exists()).toBe(false)
    answer(json(200, { decks: sampleDecks }))
    await flushPromises()
    expect(app.find('[role="status"]').exists()).toBe(false)
    expect(app.find('.empty-state').exists()).toBe(false)
    expect(app.findAll('a.deck-link')).toHaveLength(3)
  })

  it('shows the decks as cards in the order the API lists them, without iframes', async () => {
    const decks = [sampleDecks[1]!, sampleDecks[0]!, sampleDecks[2]!]
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks }),
    })
    const { app } = await home()
    expect(app.find('.empty-state').exists()).toBe(false)
    expect(app.findAll('a.deck-link').map((a) => a.attributes('href'))).toEqual(decks.map((d) => `/decks/${d.id}`))
    expect(app.findAll('.deck-card .title').map((x) => x.text())).toEqual(decks.map((d) => d.title))
    expect(app.find('iframe').exists()).toBe(false)
  })

  it('offers a retry when the list fails, and never the empty state', async () => {
    document.documentElement.lang = 'en'
    let fail = true
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => (fail ? apiError(500, 'internal') : json(200, { decks: sampleDecks })),
    })
    const { app } = await home()
    expect(app.get('[role="alert"]').text()).toBe('Could not load your decks.')
    expect(app.find('.empty-state').exists()).toBe(false)
    fail = false
    await app.get('button.retry').trigger('click')
    await flushPromises()
    expect(app.find('[role="alert"]').exists()).toBe(false)
    expect(app.findAll('a.deck-link')).toHaveLength(3)
    expect(calls.filter((c) => c.path === '/api/decks')).toHaveLength(2)
  })

  it('opens a deck page from its card', async () => {
    const deck = sampleDecks[0]!
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      [`GET /api/decks/${deck.id}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=g' }),
    })
    const { router, app } = await home()
    await app.get('a.deck-link').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe('http://127.0.0.1:3001/?spot_grant=g')
  })

  it('shows only the decks with a tag from a tag link, and all decks again from Show all', async () => {
    document.documentElement.lang = 'en'
    const sales = sampleDecks.filter((d) => d.tags.includes('sales'))
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      'GET /api/decks?tag=sales': () => json(200, { decks: sales }),
    })
    const { router, app } = await home()
    await app.get('a.tag[href="/?tag=sales"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?tag=sales')
    expect(app.get('.filter h2').text()).toBe('Tagged sales')
    expect(app.findAll('a.deck-link').map((a) => a.attributes('href'))).toEqual(sales.map((d) => `/decks/${d.id}`))
    expect(app.findAll('a.tag[aria-current="page"]').map((a) => a.text())).toEqual(['sales', 'sales'])
    await app.get('a.show-all').trigger('click')
    await flushPromises()
    expect(app.find('.filter').exists()).toBe(false)
    expect(app.findAll('a.deck-link')).toHaveLength(3)
    expect(calls.filter((c) => c.path.startsWith('/api/decks')).map((c) => c.path)).toEqual([
      '/api/decks',
      '/api/decks?tag=sales',
      '/api/decks',
    ])
  })

  it('says nothing was found for a tag no deck has, in Japanese too', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks?tag=%E5%B0%8E%E5%85%A5': noDecks,
    })
    const router = createAppRouter(createMemoryHistory())
    const app = mount(App, { global: { plugins: [router] } })
    await router.push({ path: '/', query: { tag: '導入' } })
    await flushPromises()
    expect(app.get('.filter h2').text()).toBe('タグ「導入」の資料')
    expect(app.get('.not-found h2').text()).toBe('見つかりませんでした')
    // Not the first-deck help: there are decks, just none with this tag.
    expect(app.find('.not-found code').exists()).toBe(false)
    expect(app.text()).not.toContain('Slidev の資料を build')
  })

  it('links admins, and only admins, to /admin', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    expect((await home()).app.find('a[href="/admin"]').exists()).toBe(false)
    vi.unstubAllGlobals()
    mockFetch({ 'GET /api/me': () => json(200, root), 'GET /api/decks': noDecks })
    expect((await home()).app.find('a[href="/admin"]').exists()).toBe(true)
  })

  it('signs out and goes to the sign-in page', async () => {
    document.documentElement.lang = 'en'
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': noDecks,
      'DELETE /api/session': () => new Response(null, { status: 204 }),
    })
    const { router, app } = await home()
    await app.get('header button').trigger('click')
    await flushPromises()
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'GET /api/me',
      'GET /api/decks',
      'DELETE /api/session',
    ])
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(currentUser.value).toBeNull()
  })

  it('stays and says so when signing out fails', async () => {
    document.documentElement.lang = 'en'
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': noDecks,
      'DELETE /api/session': () => apiError(500, 'internal'),
    })
    const { router, app } = await home()
    await app.get('header button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/')
    expect(app.get('[role="alert"]').text()).toBe('Could not sign out. Try again.')
  })
})
