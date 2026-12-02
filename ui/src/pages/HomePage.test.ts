import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { sampleDecks } from '../test/fake-deck-api'
import { apiError, json, mockFetch, type Call } from '../test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }
const root = { id: 1, username: 'root', role: 'admin' }
const noDecks = () => json(200, { decks: [] })

// Mounted apps, unmounted after each test so no old page still listens
// for keys on the document.
const mounted: VueWrapper[] = []

async function home(to: string = '/') {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] }, attachTo: document.body })
  mounted.push(app)
  await router.push(to)
  await flushPromises()
  return { router, app }
}

// The decks paths the page asked for, in order.
const deckCalls = (calls: Call[]) => calls.filter((c) => c.path.startsWith('/api/decks')).map((c) => c.path)

// Types into the search box and lets the typing pause pass.
async function type(app: VueWrapper, text: string) {
  await app.get('input[type="search"]').setValue(text)
  vi.advanceTimersByTime(250)
  await flushPromises()
}

describe('HomePage', () => {
  beforeEach(() => {
    currentUser.value = null
  })
  afterEach(() => {
    vi.useRealTimers()
    mounted.splice(0).forEach((app) => app.unmount())
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
    document.body.innerHTML = ''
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
    expect(app.text()).toContain("run these lines in your Slidev deck's folder")
    expect(app.find('.deck-grid').exists()).toBe(false)
  })

<<<<<<< HEAD
  it('shows the CLI publish lines for this origin, and never npx slidev-spot', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(window.location.origin).toBe('http://localhost:3000')
    expect(app.findAll('.empty-state code .text').map((c) => c.text())).toEqual([
      'export SLIDEV_SPOT_URL=http://localhost:3000',
      'export SLIDEV_SPOT_TOKEN=<token>',
      'npx http://localhost:3000/cli/slidev-spot.tgz publish .',
=======
  it('shows the CLI this origin serves, and never npx slidev-spot', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.findAll('code .text').map((c) => c.text())).toEqual([
      `export SLIDEV_SPOT_URL=${window.location.origin} SLIDEV_SPOT_TOKEN=$TOKEN`,
      `npx ${window.location.origin}/cli/slidev-spot.tgz publish .`,
>>>>>>> origin/main
    ])
    expect(app.html()).not.toContain('npx slidev-spot')
    expect(app.html()).not.toContain('curl')
  })

  it('links the empty state to Settings and to the CLI docs', async () => {
    document.documentElement.lang = 'en'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.get('.empty-state a[href="/settings"]').text()).toBe('Create a token in Settings')
    const docs = app.get('.empty-state a.docs-link')
    expect(docs.text()).toBe('How publishing works')
    expect(docs.attributes('href')).toBe('https://github.com/riita10069/slidev-spot#publishing-with-the-cli')
    expect(docs.attributes('rel')).toBe('noopener')
  })

  it('shows the Japanese empty state when lang is ja', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    const { app } = await home()
    expect(app.find('header').text()).toContain('ログアウト')
    expect(app.find('h1').text()).toBe('資料')
    expect(app.find('h2').text()).toBe('まだ資料がありません')
    expect(app.text()).toContain('Slidev の資料のフォルダでこの 3 行を実行します')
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
    expect(app.find('.publish-commands').exists()).toBe(false)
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
    const { app } = await home('/?tag=%E5%B0%8E%E5%85%A5')
    expect(app.get('.filter h2').text()).toBe('タグ「導入」の資料')
    expect(app.get('.not-found h2').text()).toBe('見つかりませんでした')
    // Not the first-deck help: there are decks, just none with this tag.
    expect(app.find('.not-found code').exists()).toBe(false)
    expect(app.text()).not.toContain('Slidev の資料を build')
  })

  it('searches as you type, keeps the words in the address and shows the hits in server order', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const hits = [{ ...sampleDecks[2]!, snippet: 'Buttons, inputs, cards' }, sampleDecks[0]!]
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      'GET /api/decks?q=retail+cards': () => json(200, { decks: hits }),
    })
    const { router, app } = await home()
    await app.get('input[type="search"]').setValue('retail')
    vi.advanceTimersByTime(100)
    await app.get('input[type="search"]').setValue('retail cards ')
    vi.advanceTimersByTime(150)
    await flushPromises()
    // Still typing: nothing asked yet.
    expect(router.currentRoute.value.fullPath).toBe('/')
    vi.advanceTimersByTime(100)
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?q=retail+cards')
    expect(app.findAll('a.deck-link').map((a) => a.attributes('href'))).toEqual(hits.map((d) => `/decks/${d.id}`))
    expect(app.get('.deck-card .snippet').text()).toBe('Buttons, inputs, cards')
    // The space typed last stays in the box.
    expect((app.get('input[type="search"]').element as HTMLInputElement).value).toBe('retail cards ')
    expect(deckCalls(calls)).toEqual(['/api/decks', '/api/decks?q=retail+cards'])
  })

  it('searches at once on Enter, and lists all decks again when the box is cleared', async () => {
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      'GET /api/decks?q=q4': () => json(200, { decks: [sampleDecks[0]] }),
    })
    const { router, app } = await home()
    const box = app.get('input[type="search"]')
    await box.setValue('q4')
    await box.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?q=q4')
    expect(app.findAll('a.deck-link')).toHaveLength(1)
    await app.get('button.clear').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/')
    expect(app.findAll('a.deck-link')).toHaveLength(3)
    expect(deckCalls(calls)).toEqual(['/api/decks', '/api/decks?q=q4', '/api/decks'])
  })

  it('opens with the search from the address and gets it back with Back from a deck', async () => {
    const deck = sampleDecks[0]!
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks?q=retail': () => json(200, { decks: [deck] }),
      [`GET /api/decks/${deck.id}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=g' }),
    })
    const { router, app } = await home('/?q=retail')
    expect((app.get('input[type="search"]').element as HTMLInputElement).value).toBe('retail')
    await app.get('a.deck-link').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    router.back()
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?q=retail')
    expect((app.get('input[type="search"]').element as HTMLInputElement).value).toBe('retail')
    expect(app.findAll('a.deck-link')).toHaveLength(1)
    expect(deckCalls(calls)).toEqual(['/api/decks?q=retail', `/api/decks/${deck.id}`, '/api/decks?q=retail'])
  })

  it('searches within a tag, and keeps the search when Show all drops the tag', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    document.documentElement.lang = 'en'
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks?tag=sales': () => json(200, { decks: [sampleDecks[0], sampleDecks[2]] }),
      'GET /api/decks?q=retail&tag=sales': () => json(200, { decks: [sampleDecks[0]] }),
      'GET /api/decks?q=retail': () => json(200, { decks: [sampleDecks[0]] }),
    })
    const { router, app } = await home('/?tag=sales')
    expect(app.get('.filter h2').text()).toBe('Tagged sales')
    await type(app, 'retail')
    expect(router.currentRoute.value.query).toEqual({ tag: 'sales', q: 'retail' })
    expect(app.get('.filter h2').text()).toBe('Tagged sales')
    expect(app.findAll('a.deck-link')).toHaveLength(1)
    await app.get('a.show-all').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?q=retail')
    expect(app.find('.filter').exists()).toBe(false)
    expect(deckCalls(calls)).toEqual(['/api/decks?tag=sales', '/api/decks?q=retail&tag=sales', '/api/decks?q=retail'])
  })

  it('keeps the box empty when it is cleared while a search is still navigating', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    let me: () => void = () => {}
    let slow = false
    const calls = mockFetch({
      // The guard waits for /api/me before each navigation lands.
      'GET /api/me': () =>
        slow ? new Promise<Response>((resolve) => (me = () => resolve(json(200, aiko)))) : json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      'GET /api/decks?q=a': () => json(200, { decks: [sampleDecks[0]] }),
    })
    const { router, app } = await home()
    slow = true
    await type(app, 'a')
    const held = me
    await app.get('button.clear').trigger('click')
    await flushPromises()
    held()
    me()
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/')
    expect((app.get('input[type="search"]').element as HTMLInputElement).value).toBe('')
    expect(app.findAll('a.deck-link')).toHaveLength(3)
    expect(deckCalls(calls)).toEqual(['/api/decks'])
  })

  it('follows the box again after the address changed under the typing', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks?q=a': () => json(200, { decks: [sampleDecks[0]] }),
      'GET /api/decks?q=z': () => json(200, { decks: [] }),
    })
    const { router, app } = await home('/?q=a')
    const box = app.get('input[type="search"]')
    await box.setValue('ab')
    await router.replace('/?q=z')
    await flushPromises()
    await box.setValue('a')
    vi.advanceTimersByTime(250)
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?q=a')
    expect(app.findAll('a.deck-link')).toHaveLength(1)
  })

  it('says nothing was found for a search with no hits, not how to publish a first deck', async () => {
    document.documentElement.lang = 'en'
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks?q=nothing': noDecks })
    const { app } = await home('/?q=nothing')
    expect(app.get('.not-found h2').text()).toBe('No decks found')
    expect(app.get('.not-found').text()).toContain('Try a shorter or different word.')
    expect(app.find('.not-found code').exists()).toBe(false)
    expect(app.find('a[href="/settings"].token-link').exists()).toBe(false)
    expect(app.text()).not.toContain('No decks yet')
  })

  it('shows only the newest search, whatever order the answers come in', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const answers: Record<string, (r: Response) => void> = {}
    const later = (key: string) => () => new Promise<Response>((resolve) => (answers[key] = resolve))
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: sampleDecks }),
      'GET /api/decks?q=sales': later('sales'),
      'GET /api/decks?q=design': later('design'),
    })
    const { app } = await home()
    await type(app, 'sales')
    await type(app, 'design')
    // The cards stay, dimmed, while the search runs.
    expect(app.get('.deck-grid').attributes('aria-busy')).toBe('true')
    answers.design!(json(200, { decks: [sampleDecks[2]] }))
    await flushPromises()
    answers.sales!(json(200, { decks: [sampleDecks[0], sampleDecks[2]] }))
    await flushPromises()
    expect(app.findAll('a.deck-link').map((a) => a.attributes('href'))).toEqual([`/decks/${sampleDecks[2]!.id}`])
    expect(app.get('.deck-grid').attributes('aria-busy')).toBeUndefined()
  })

  it('focuses the search box on / outside a text field, and the first result on ArrowDown', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': () => json(200, { decks: sampleDecks }) })
    const { app } = await home()
    const box = app.get('input[type="search"]').element as HTMLInputElement
    const slash = (target: EventTarget) => {
      const e = new KeyboardEvent('keydown', { key: '/', bubbles: true, cancelable: true })
      target.dispatchEvent(e)
      return e
    }
    ;(app.get('a.deck-link').element as HTMLElement).focus()
    expect(slash(document.activeElement!).defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(box)
    // In the box, / is just a character.
    expect(slash(box).defaultPrevented).toBe(false)
    await app.get('input[type="search"]').trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement).toBe(app.get('a.deck-link').element)
    expect((document.activeElement as HTMLAnchorElement).getAttribute('href')).toBe(`/decks/${sampleDecks[0]!.id}`)
  })

  it('leaves / alone in another text field', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': noDecks })
    await home()
    const other = document.createElement('textarea')
    document.body.append(other)
    other.focus()
    const e = new KeyboardEvent('keydown', { key: '/', bubbles: true, cancelable: true })
    other.dispatchEvent(e)
    expect(e.defaultPrevented).toBe(false)
    expect(document.activeElement).toBe(other)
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
