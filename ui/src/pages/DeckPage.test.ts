import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import DeckPage from './DeckPage.vue'
import { currentUser } from '../session'
import { fakeDeckFetch, noStats, sampleDecks, sampleStats, sampleVersions } from '../test/fake-deck-api'
import { apiError, json, mockFetch, type Call } from '../test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }
const deck = sampleDecks[0]!
const path = `/api/decks/${deck.id}`
const frame = (grant: string) => `http://127.0.0.1:3001/?spot_grant=${grant}`

// Every sample deck's history; the first one's is sampleVersions.
const versionRoutes = Object.fromEntries(
  sampleDecks.map((d, i) => [
    `GET /api/decks/${d.id}/versions`,
    () => json(200, { versions: i === 0 ? sampleVersions : [{ ...sampleVersions[2]!, latest: true }] }),
  ]),
)

// The views of each sample deck, for its owner; all of them for the first.
const tz = -new Date().getTimezoneOffset()
const statsPath = (id: string) => `/api/decks/${id}/stats?tz=${tz}`
const statsRoutes = Object.fromEntries(
  sampleDecks.map((d, i) => [`GET ${statsPath(d.id)}`, () => json(200, i === 0 ? sampleStats : noStats)]),
)

function mock(routes: Parameters<typeof mockFetch>[0]) {
  return mockFetch({ ...versionRoutes, ...statsRoutes, ...routes })
}

// Version 2 of the first deck, as GET /api/decks/{id}/versions/2 answers.
const version2 = {
  ...deck,
  title: sampleVersions[1]!.title,
  version: 2,
  latestVersion: 3,
  url: `/decks/${deck.id}/versions/2`,
  updatedAt: sampleVersions[1]!.publishedAt,
  frameUrl: frame('v2'),
}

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
    mock({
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
    mock({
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
    const calls = mock({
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
    const calls = mock({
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
    // Each visit asks for the deck's versions too, and for its owner its views.
    const stats = statsPath(deck.id)
    expect(calls.map((c) => c.path)).toEqual(['/api/me', `${path}/versions`, path, stats, '/api/me', `${path}/versions`, path, stats])
  })

  it('treats page 0 or a page that is not a number as no page', async () => {
    mock({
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
    const calls = mock({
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
    expect(calls.map((c) => c.path).sort()).toEqual(['/api/me', path, `${path}/versions`].sort())
  })

  it('says so when the deck is not found', async () => {
    mock({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks/nope': () => apiError(404, 'not_found') })
    const { app } = await open('/decks/nope')
    expect(app.get('h1').text()).toBe('Deck not found')
    expect(app.find('iframe').exists()).toBe(false)
    expect(app.find('button.retry').exists()).toBe(false)
    expect(app.get('a.back').text()).toBe('All decks')
  })

  it('offers a retry when opening fails', async () => {
    let fail = true
    mock({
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
    mock({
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
    mock({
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

  it('shows the deck\'s views under its versions to its owner', async () => {
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
    })
    const { app } = await open(`/decks/${deck.id}`)
    const below = app.get('.deck-frame .below')
    expect(below.get('.version-history + .deck-stats h2').text()).toBe('Views')
    expect(below.get('.deck-stats .total-number').text()).toBe('96')
    // Who opened it lately, not how far the views got.
    expect(below.find('.deck-stats .chart.pages').exists()).toBe(false)
    expect(below.get('.deck-stats .chart.recent h3').text()).toBe('Recent opens')
    expect(below.findAll('.deck-stats .chart.recent .open-by').map((s) => s.text())).toEqual([
      'ben',
      'Not named',
      'aiko',
      'hanako.yamada-retail-planning-osaka',
      'Not named',
      'aiko',
    ])
    // The version choice lists the history DeckPage loaded.
    expect(below.findAll('.deck-stats option').map((o) => o.text())).toEqual([
      'All versions',
      'Version 3',
      'Version 2',
      'Version 1',
    ])
    expect(calls.filter((c) => c.path.startsWith(`${path}/stats`)).map((c) => c.path)).toEqual([statsPath(deck.id)])
  })

  it('never asks for the views of a deck that is not the viewer\'s, nor signed out', async () => {
    const others = sampleDecks[2]!
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET /api/decks/${others.id}`]: () => json(200, { ...others, frameUrl: frame('b') }),
      [`GET /api/decks/${others.id}/versions/1`]: () =>
        json(200, { ...others, version: 1, latestVersion: 2, frameUrl: frame('c') }),
    })
    const { router, app } = await open(`/decks/${others.id}`)
    expect(app.get('h1').text()).toBe(others.title)
    expect(app.find('.deck-stats').exists()).toBe(false)
    await router.push(`/decks/${others.id}/versions/1`)
    await flushPromises()
    expect(app.find('.old-version').exists()).toBe(true)
    expect(app.find('.deck-stats').exists()).toBe(false)
    expect(calls.some((c) => c.path.includes('/stats'))).toBe(false)
    currentUser.value = null
    const signedOut = mock({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      [`GET ${path}`]: () => json(200, { ...deck, owner: false, visibility: undefined, frameUrl: frame('d') }),
    })
    await router.push(`/decks/${deck.id}`)
    await flushPromises()
    expect(app.get('iframe').attributes('src')).toBe(frame('d'))
    expect(app.find('.deck-stats').exists()).toBe(false)
    expect(signedOut.map((c) => c.path)).toContain(path)
    expect(signedOut.some((c) => c.path.includes('/stats'))).toBe(false)
  })

  it('makes and copies a share link from the deck page: Share, Create link, Copy', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const url = 'http://localhost:8080/s/tok-1'
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: 'http://127.0.0.1:3001/?spot_grant=a' }),
      'GET /api/me/groups': () => json(200, { groups: [] }),
      [`GET ${path}/links`]: () => json(200, { links: [] }),
      [`POST ${path}/links`]: () =>
        json(201, { id: 1, version: 3, createdAt: '2026-12-01T10:00:00Z', expiresAt: '2026-12-08T10:00:00Z', url }),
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
    expect(JSON.parse(calls.find((c) => c.method === 'POST')!.init.body as string)).toEqual({
      expiresIn: 604800,
      version: 3,
    })
    expect(app.get('li.row .kind').text()).toBe('Version 3')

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

  it('shares the version showing, or the latest, from an older version\'s page', async () => {
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/2`]: () => json(200, version2),
      'GET /api/me/groups': () => json(200, { groups: [] }),
      [`GET ${path}/links`]: () => json(200, { links: [] }),
      [`POST ${path}/links`]: (call) => {
        const { version } = JSON.parse(call.init.body as string) as { version: number | 'latest' }
        const n = calls.filter((c) => c.method === 'POST').length
        const at = { createdAt: '2026-12-01T10:00:00Z', expiresAt: '2026-12-08T10:00:00Z' }
        return json(201, { id: n, version, ...at, url: `http://localhost:8080/s/tok-${n}` })
      },
    })
    const { app } = await open(`/decks/${deck.id}/versions/2`)
    await app.get('button.share-open').trigger('click')
    await flushPromises()
    const pin = app.get<HTMLSelectElement>('.pin select')
    expect(pin.findAll('option').map((o) => o.text())).toEqual(['This version (2)', 'Always the latest (now 3)'])
    await app.get('button.create-link').trigger('click')
    await flushPromises()
    await pin.setValue('latest')
    await app.get('button.create-link').trigger('click')
    await flushPromises()
    const posts = calls.filter((c) => c.method === 'POST').map((c) => JSON.parse(c.init.body as string))
    expect(posts).toEqual([
      { expiresIn: 604800, version: 2 },
      { expiresIn: 604800, version: 'latest' },
    ])
    expect(app.findAll('li.row .kind').map((k) => k.text())).toEqual(['Latest version', 'Version 2'])
  })

  it('lists the deck\'s versions below it, the latest showing', async () => {
    mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
    })
    const { app } = await open(`/decks/${deck.id}`)
    const rows = app.findAll('.version-history a.row')
    expect(rows.map((r) => r.get('.number').text())).toEqual(['Version 3', 'Version 2', 'Version 1'])
    expect(rows.map((r) => r.attributes('aria-current'))).toEqual(['page', undefined, undefined])
    expect(app.find('.old-version').exists()).toBe(false)
  })

  it('opens an older version from the history, says it is not the latest, and links back', async () => {
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
      [`GET ${path}/versions/2`]: () => json(200, version2),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    await app.findAll('.version-history a.row')[1]!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}/versions/2`)
    expect(app.get('h1').text()).toBe(version2.title)
    expect(app.get('iframe').attributes('src')).toBe(frame('v2'))
    expect(app.get('.old-text').text()).toBe('You are looking at version 2. It is not the latest.')
    expect(app.findAll('.version-history a.row').map((r) => r.attributes('aria-current'))).toEqual([
      undefined,
      'page',
      undefined,
    ])
    expect(calls.filter((c) => c.path === `${path}/versions`)).toHaveLength(2)
    const latest = app.get('a.latest-link')
    expect(latest.text()).toBe('Open the latest version')
    expect(latest.attributes('href')).toBe(`/decks/${deck.id}`)
    await latest.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe(frame('a'))
    expect(app.find('.old-version').exists()).toBe(false)
  })

  it('shows no notice on the latest version\'s own page', async () => {
    mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/3`]: () => json(200, { ...deck, latestVersion: 3, frameUrl: frame('v3') }),
    })
    const { app } = await open(`/decks/${deck.id}/versions/3`)
    expect(app.get('iframe').attributes('src')).toBe(frame('v3'))
    expect(app.find('.old-version').exists()).toBe(false)
    expect(app.get('.version-history a[aria-current="page"] .number').text()).toBe('Version 3')
  })

  it('restores an older version for its owner, after asking, and opens the deck', async () => {
    let restored = false
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/2`]: () => json(200, version2),
      [`POST ${path}/rollback`]: () => {
        restored = true
        return json(201, { ...deck, title: version2.title, version: 4 })
      },
      [`GET ${path}`]: () => json(200, { ...deck, title: version2.title, version: 4, frameUrl: frame('v4') }),
      [`GET ${path}/versions`]: () =>
        json(200, {
          versions: [
            { ...sampleVersions[1]!, version: 4, restoredFrom: 2, latest: true, url: `/decks/${deck.id}/versions/4` },
            ...sampleVersions.map((v) => ({ ...v, latest: false })),
          ],
        }),
    })
    const { router, app } = await open(`/decks/${deck.id}/versions/2`)
    await app.get('.old-version button.ask').trigger('click')
    await flushPromises()
    expect(restored).toBe(false)
    // Restoring removes nothing, so its second step is not the red one.
    expect(app.get('.old-version button.confirm').classes()).toContain('variant-primary')
    expect(app.get('.old-version [role="group"]').attributes('aria-label')).toBe('Restore this version: version 2')
    await app.get('.old-version button.confirm').trigger('click')
    await flushPromises()
    expect(JSON.parse(calls.find((c) => c.method === 'POST')!.init.body as string)).toEqual({ version: 2 })
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe(frame('v4'))
    expect(app.find('.old-version').exists()).toBe(false)
    const first = app.get('.version-history a.row')
    expect(first.get('.number').text()).toBe('Version 4')
    expect(first.get('.restored').text()).toBe('Restored from version 2')
    expect(first.attributes('aria-current')).toBe('page')
  })

  it('shows a restore in flight only on the version it restores', async () => {
    let answer: (r: Response) => void = () => {}
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/2`]: () => json(200, version2),
      [`GET ${path}/versions/1`]: () =>
        json(200, { ...version2, title: sampleVersions[2]!.title, version: 1, frameUrl: frame('v1') }),
      [`POST ${path}/rollback`]: () => new Promise<Response>((resolve) => (answer = resolve)),
    })
    const { router, app } = await open(`/decks/${deck.id}/versions/2`)
    await app.get('.old-version button.ask').trigger('click')
    await flushPromises()
    await app.get('.old-version button.confirm').trigger('click')
    await flushPromises()
    expect(app.get('.old-version .restoring').text()).toBe('Restoring version 2…')
    expect(app.get('.old-version button.ask').attributes('disabled')).toBeDefined()
    await router.push(`/decks/${deck.id}/versions/1`)
    await flushPromises()
    expect(app.get('.old-text').text()).toBe('You are looking at version 1. It is not the latest.')
    expect(app.find('.old-version .restoring').exists()).toBe(false)
    expect(app.get('.old-version button.ask').attributes('disabled')).toBeUndefined()
    const before = calls.filter((c) => c.path === `${path}/versions`).length
    answer(json(201, { ...deck, version: 4 }))
    await flushPromises()
    // The viewer stays where they went, and the history is asked for again.
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}/versions/1`)
    expect(calls.filter((c) => c.path === `${path}/versions`)).toHaveLength(before + 1)
  })

  it('keeps a version\'s restore pending while another version\'s starts and ends', async () => {
    const answers: ((r: Response) => void)[] = []
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/2`]: () => json(200, version2),
      [`GET ${path}/versions/1`]: () => json(200, { ...version2, version: 1, frameUrl: frame('v1') }),
      [`POST ${path}/rollback`]: () => new Promise<Response>((resolve) => answers.push(resolve)),
    })
    const restoreHere = async () => {
      await app.get('.old-version button.ask').trigger('click')
      await flushPromises()
      await app.get('.old-version button.confirm').trigger('click')
      await flushPromises()
    }
    const { router, app } = await open(`/decks/${deck.id}/versions/2`)
    await restoreHere()
    await router.push(`/decks/${deck.id}/versions/1`)
    await flushPromises()
    await restoreHere()
    await router.push(`/decks/${deck.id}/versions/2`)
    await flushPromises()
    expect(app.get('.old-version button.ask').attributes('disabled')).toBeDefined()
    answers[1]!(json(201, { ...deck, version: 4 }))
    await flushPromises()
    expect(app.get('.old-version .restoring').text()).toBe('Restoring version 2…')
    expect(app.get('.old-version button.ask').attributes('disabled')).toBeDefined()
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(2)
  })

  it('stays on the version and says why when a restore fails', async () => {
    mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}/versions/2`]: () => json(200, version2),
      [`POST ${path}/rollback`]: () => apiError(400, 'invalid_version'),
    })
    const { router, app } = await open(`/decks/${deck.id}/versions/2`)
    await app.get('.old-version button.ask').trigger('click')
    await flushPromises()
    await app.get('.old-version button.confirm').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}/versions/2`)
    expect(app.get('.old-version [role="alert"]').text()).toBe(
      'The deck has no version of that number. The list has been refreshed.',
    )
    expect(app.get('.old-version button.ask').attributes('disabled')).toBeUndefined()
  })

  it('offers no restore of someone else\'s deck, nor signed out', async () => {
    const others = sampleDecks[2]!
    mock({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      [`GET /api/decks/${others.id}/versions/1`]: () =>
        json(200, { ...others, owner: false, version: 1, latestVersion: 2, frameUrl: frame('o1') }),
      [`GET /api/decks/${others.id}/versions`]: () =>
        // Signed out, the API names no publisher.
        json(200, { versions: sampleVersions.slice(1).map(({ publishedBy: _, ...v }) => ({ ...v, latest: v.version === 2 })) }),
    })
    const { router, app } = await open(`/decks/${others.id}/versions/1`)
    expect(router.currentRoute.value.path).toBe(`/decks/${others.id}/versions/1`)
    expect(app.get('.old-text').text()).toBe('You are looking at version 1. It is not the latest.')
    expect(app.find('a.latest-link').exists()).toBe(true)
    expect(app.find('.old-version button').exists()).toBe(false)
    expect(app.find('.version-history .by').exists()).toBe(false)
  })

  it('says so when a version is not found', async () => {
    mock({ 'GET /api/me': () => json(200, aiko), [`GET ${path}/versions/9`]: () => apiError(404, 'not_found') })
    const { app } = await open(`/decks/${deck.id}/versions/9`)
    expect(app.get('h1').text()).toBe('Deck not found')
    expect(app.find('iframe').exists()).toBe(false)
  })

  it('offers a retry when the versions do not load', async () => {
    let fail = true
    mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
      [`GET ${path}/versions`]: () => (fail ? apiError(500, 'internal') : json(200, { versions: sampleVersions })),
    })
    const { app } = await open(`/decks/${deck.id}`)
    expect(app.get('iframe').attributes('src')).toBe(frame('a'))
    expect(app.get('.versions-failed [role="alert"]').text()).toBe('Could not load the versions.')
    fail = false
    await app.get('button.retry-versions').trigger('click')
    await flushPromises()
    expect(app.findAll('.version-history a.row')).toHaveLength(3)
  })

  it('shows Delete deck to the deck\'s owner only, never to another user nor signed out', async () => {
    const others = sampleDecks[2]!
    mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
      [`GET /api/decks/${others.id}`]: () => json(200, { ...others, frameUrl: frame('b') }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    expect(app.get('.deck-frame .top .actions button.delete-open').text()).toBe('Delete deck')
    await router.push(`/decks/${others.id}`)
    await flushPromises()
    expect(app.get('h1').text()).toBe(others.title)
    expect(app.find('.delete-open').exists()).toBe(false)
    expect(app.find('.delete-confirm').exists()).toBe(false)
    app.unmount()

    // Signed out, a public deck: the server says owner false.
    mock({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      [`GET ${path}`]: () => json(200, { ...deck, owner: false, frameUrl: frame('c') }),
    })
    const signedOut = (await open(`/decks/${deck.id}`)).app
    expect(signedOut.get('iframe').attributes('src')).toBe(frame('c'))
    expect(signedOut.find('.delete-open').exists()).toBe(false)
    expect(signedOut.find('.delete-confirm').exists()).toBe(false)
  })

  it('deletes the owner\'s deck after asking and goes to the list, which no longer has it', async () => {
    const fake = fakeDeckFetch({ ...aiko, role: 'user', source: 'local' }, sampleDecks)
    const calls: Call[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init: RequestInit = {}) => {
        calls.push({ method: init.method ?? 'GET', path: input, init })
        return fake(input, init)
      }),
    )
    const { router, app } = await open('/')
    expect(app.findAll('.deck-card .title').map((x) => x.text())).toContain(deck.title)
    await router.push(`/decks/${deck.id}`)
    await flushPromises()
    await app.get('button.delete-open').trigger('click')
    expect(app.get('.deck-delete-control dialog').text()).toContain(`Delete “${deck.title}”?`)
    // Opening asks first: nothing is deleted yet.
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    await app.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual([path])
    expect(router.currentRoute.value.fullPath).toBe('/')
    expect(app.findAll('.deck-card .title').map((x) => x.text())).toEqual(sampleDecks.slice(1).map((d) => d.title))
    // The deck page was replaced, so Back does not lead to the deleted deck.
    router.back()
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/')
  })

  it('disables Delete deck while the delete is in flight', async () => {
    let answer: (r: Response) => void = () => {}
    const calls = mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
      [`DELETE ${path}`]: () => new Promise<Response>((resolve) => (answer = resolve)),
      'GET /api/decks': () => json(200, { decks: sampleDecks.slice(1) }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    await app.get('button.delete-open').trigger('click')
    await app.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(app.get('button.delete-open').attributes('disabled')).toBeDefined()
    expect(app.get('button.delete-confirm').attributes('disabled')).toBeDefined()
    expect(app.get('button.delete-confirm').text()).toBe('Deleting…')
    await app.get('button.delete-confirm').trigger('click')
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
    answer(new Response(null, { status: 204 }))
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/')
    expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(1)
  })

  it('goes to the list when the deck is already gone (404)', async () => {
    mock({
      'GET /api/me': () => json(200, aiko),
      [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
      [`DELETE ${path}`]: () => apiError(404, 'not_found'),
      'GET /api/decks': () => json(200, { decks: sampleDecks.slice(1) }),
    })
    const { router, app } = await open(`/decks/${deck.id}`)
    await app.get('button.delete-open').trigger('click')
    await app.get('button.delete-confirm').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/')
    expect(app.findAll('.deck-card .title').map((x) => x.text())).toEqual(sampleDecks.slice(1).map((d) => d.title))
  })

  it('stays on the deck and says why, in the viewer\'s language, when a delete fails', async () => {
    for (const [lang, failed] of [
      ['en', 'Could not delete this deck. Try again.'],
      ['ja', 'この資料を削除できませんでした。もう一度お試しください。'],
    ] as const) {
      document.documentElement.lang = lang
      mock({
        'GET /api/me': () => json(200, aiko),
        [`GET ${path}`]: () => json(200, { ...deck, frameUrl: frame('a') }),
        [`DELETE ${path}`]: () => apiError(500, 'internal'),
      })
      const { router, app } = await open(`/decks/${deck.id}`)
      await app.get('button.delete-open').trigger('click')
      await app.get('button.delete-confirm').trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
      expect(app.get('h1').text()).toBe(deck.title)
      expect(app.get('iframe').attributes('src')).toBe(frame('a'))
      expect(app.get('.deck-delete-control [role="alert"]').text()).toBe(failed)
      expect(app.get('button.delete-confirm').attributes('disabled')).toBeUndefined()
      app.unmount()
    }
  })

  it('speaks Japanese on an older version', async () => {
    document.documentElement.lang = 'ja'
    mock({ 'GET /api/me': () => json(200, aiko), [`GET ${path}/versions/2`]: () => json(200, version2) })
    const { app } = await open(`/decks/${deck.id}/versions/2`)
    expect(app.get('.old-text').text()).toBe('いま見ているのは版 2 で、最新の版ではありません。')
    expect(app.get('a.latest-link').text()).toBe('最新の版を開く')
    expect(app.get('.old-version button.ask').text()).toBe('この版に戻す')
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    mock({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks/nope': () => apiError(404, 'not_found') })
    const { app } = await open('/decks/nope')
    expect(app.get('h1').text()).toBe('資料が見つかりません')
    expect(app.get('a.back').text()).toBe('資料の一覧')
  })
})
