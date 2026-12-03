import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { api } from './api/client'
import App from './App.vue'
import { createAppRouter } from './router'
import { afterSignIn, currentUser, signInFor } from './session'
import { apiError, json, mockFetch } from './test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }

async function start(path: string) {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] } })
  await router.push(path)
  await flushPromises()
  return { router, app }
}

describe('router guard', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
    currentUser.value = null
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('loads /api/me and shows the home page when signed in', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko) })
    const { router, app } = await start('/')
    expect(router.currentRoute.value.path).toBe('/')
    expect(currentUser.value).toEqual(aiko)
    expect(app.text()).toContain('aiko')
  })

  it('goes to the sign-in page when /api/me says 401', async () => {
    mockFetch({ 'GET /api/me': () => apiError(401, 'unauthenticated') })
    const { router, app } = await start('/')
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(app.find('form').exists()).toBe(true)
  })

  it('keeps the page asked for when it sends a visitor to sign in', async () => {
    mockFetch({ 'GET /api/me': () => apiError(401, 'unauthenticated') })
    const { router } = await start('/admin?tab=groups')
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(router.currentRoute.value.query).toEqual({ next: '/admin?tab=groups' })
  })

  it('sends a known user from the sign-in page to its next page', async () => {
    mockFetch({
      'GET /api/me': () => json(200, { id: 1, username: 'root', role: 'admin' }),
      'GET /api/admin/users': () => json(200, { users: [] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    })
    const { router } = await start('/')
    await router.push('/signin?next=%2Fadmin')
    // The admin page's code loads lazily, which can take longer than a flush.
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe('/admin'))
  })

  it('sends a known user from the sign-in page in any case to its next page', async () => {
    mockFetch({
      'GET /api/me': () => json(200, { id: 1, username: 'root', role: 'admin' }),
      'GET /api/admin/users': () => json(200, { users: [] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    })
    const { router } = await start('/')
    await router.push('/SignIn?next=%2Fadmin')
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe('/admin'))
  })

  it('never makes the sign-in page the next page, in any case', () => {
    expect(signInFor('/SignIn?x=1')).toBe('/signin')
    expect(afterSignIn('/SIGNIN')).toBe('/')
    expect(afterSignIn('/signin?next=%2Fadmin')).toBe('/')
  })

  it('opens the sign-in page without calling the API', async () => {
    const calls = mockFetch({})
    const { router } = await start('/signin')
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(calls).toEqual([])
  })

  it('sends a known user from the sign-in page home', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko) })
    const { router } = await start('/')
    await router.push('/signin')
    expect(router.currentRoute.value.path).toBe('/')
  })

  it('opens a public deck signed out, without a user', async () => {
    mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      'GET /api/decks/abc': () =>
        json(200, {
          id: 'abc',
          name: 'talk',
          title: 'Public talk',
          tags: [],
          url: 'http://app.test/decks/abc',
          frameUrl: 'http://decks.test/?grant=x',
          updatedAt: '2026-01-01T00:00:00Z',
          owner: false,
        }),
    })
    const { router, app } = await start('/decks/abc')
    expect(router.currentRoute.value.path).toBe('/decks/abc')
    expect(currentUser.value).toBeNull()
    expect(app.text()).toContain('Public talk')
  })

  it('opens a version of a deck on the deck page, signed out too', async () => {
    const calls = mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      'GET /api/decks/abc/versions': () =>
        json(200, {
          versions: [
            { version: 2, title: 'Public talk', publishedAt: '2026-01-02T00:00:00Z', url: 'http://app.test/decks/abc/versions/2', latest: true },
            { version: 1, title: 'Old talk', publishedAt: '2026-01-01T00:00:00Z', url: 'http://app.test/decks/abc/versions/1', latest: false },
          ],
        }),
      'GET /api/decks/abc/versions/1': () =>
        json(200, {
          id: 'abc',
          name: 'talk',
          title: 'Old talk',
          tags: [],
          version: 1,
          latestVersion: 2,
          url: 'http://app.test/decks/abc/versions/1',
          frameUrl: 'http://decks.test/?grant=v1',
          updatedAt: '2026-01-01T00:00:00Z',
          owner: false,
        }),
    })
    const { router, app } = await start('/decks/abc/versions/1')
    expect(router.currentRoute.value.path).toBe('/decks/abc/versions/1')
    expect(currentUser.value).toBeNull()
    expect(app.get('h1').text()).toBe('Old talk')
    expect(app.find('.old-version').exists()).toBe(true)
    expect(calls.map((c) => c.path).sort()).toEqual(['/api/decks/abc/versions', '/api/decks/abc/versions/1', '/api/me'])
  })

  it('sends a signed-out visitor of a version they may not see to sign in', async () => {
    mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      'GET /api/decks/abc/versions': () => apiError(401, 'unauthenticated'),
      'GET /api/decks/abc/versions/1': () => apiError(401, 'unauthenticated'),
    })
    const { router } = await start('/decks/abc/versions/1')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(router.currentRoute.value.query).toEqual({ next: '/decks/abc/versions/1' })
  })

  it('opens a share link\'s deck for anyone, without asking for a user', async () => {
    const calls = mockFetch({
      'GET /api/shared/tok-1': () =>
        json(200, {
          title: 'Shared talk',
          tags: [],
          updatedAt: '2026-01-01T00:00:00Z',
          expiresAt: '2026-01-08T00:00:00Z',
          frameUrl: 'http://decks.test/?spot_grant=x',
        }),
    })
    const { router, app } = await start('/s/tok-1')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/s/tok-1')
    expect(app.text()).toContain('Shared talk')
    expect(calls.map((c) => c.path)).toEqual(['/api/shared/tok-1'])
  })

  it('keeps a signed-in user on a share link\'s deck, without asking for the user', async () => {
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks': () => json(200, { decks: [] }),
      'GET /api/shared/tok-1': () =>
        json(200, {
          title: 'Shared talk',
          tags: [],
          updatedAt: '2026-01-01T00:00:00Z',
          expiresAt: '2026-01-08T00:00:00Z',
          frameUrl: 'http://decks.test/?spot_grant=x',
        }),
    })
    const { router, app } = await start('/')
    expect(currentUser.value).toEqual(aiko)
    calls.length = 0
    await router.push('/s/tok-1')
    await vi.waitFor(() => expect(app.text()).toContain('Shared talk'))
    expect(router.currentRoute.value.path).toBe('/s/tok-1')
    expect(calls.map((c) => c.path)).toEqual(['/api/shared/tok-1'])
  })

  it('stays on a share link\'s page when its call says 401', async () => {
    mockFetch({ 'GET /api/shared/tok-1': () => apiError(401, 'unauthenticated') })
    const { router } = await start('/s/tok-1')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/s/tok-1')
  })

  it('shows a guest page signed in with the user it loaded', async () => {
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/decks/abc': () =>
        json(200, {
          id: 'abc',
          name: 'talk',
          title: 'Public talk',
          tags: [],
          url: 'http://app.test/decks/abc',
          frameUrl: 'http://decks.test/?grant=x',
          updatedAt: '2026-01-01T00:00:00Z',
          owner: false,
        }),
    })
    const { router, app } = await start('/decks/abc')
    expect(router.currentRoute.value.path).toBe('/decks/abc')
    expect(currentUser.value).toEqual(aiko)
    expect(app.find('.user-menu').exists()).toBe(true)
  })

  it('sends a signed-out visitor of a deck they may not see to sign in', async () => {
    mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      'GET /api/decks/abc': () => apiError(401, 'unauthenticated'),
    })
    const { router } = await start('/decks/abc')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(router.currentRoute.value.query).toEqual({ next: '/decks/abc' })
  })

  it('opens a public deck at a page signed out', async () => {
    mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      'GET /api/decks/abc': () =>
        json(200, {
          id: 'abc',
          name: 'talk',
          title: 'Public talk',
          tags: [],
          url: 'http://app.test/decks/abc',
          frameUrl: 'http://decks.test/?spot_grant=x',
          updatedAt: '2026-01-01T00:00:00Z',
          owner: false,
        }),
    })
    const { router, app } = await start('/decks/abc/2')
    expect(router.currentRoute.value.path).toBe('/decks/abc/2')
    expect(router.currentRoute.value.params).toEqual({ id: 'abc', page: '2' })
    expect(currentUser.value).toBeNull()
    expect(app.get('iframe').attributes('src')).toBe('http://decks.test/2?spot_grant=x#/2')
  })

  it('keeps a deck\'s page through sign-in', async () => {
    let signedIn = false
    mockFetch({
      'GET /api/me': () => (signedIn ? json(200, aiko) : apiError(401, 'unauthenticated')),
      'GET /api/decks/abc': () =>
        signedIn
          ? json(200, {
              id: 'abc',
              name: 'talk',
              title: 'Team talk',
              tags: [],
              url: 'http://app.test/decks/abc',
              frameUrl: 'http://decks.test/?spot_grant=x',
              updatedAt: '2026-01-01T00:00:00Z',
              owner: false,
            })
          : apiError(401, 'unauthenticated'),
    })
    const { router, app } = await start('/decks/abc/3')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(router.currentRoute.value.query).toEqual({ next: '/decks/abc/3' })
    // The sign-in page goes on to next= once signed in.
    signedIn = true
    await router.push(afterSignIn(router.currentRoute.value.query.next))
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/decks/abc/3')
    expect(app.get('iframe').attributes('src')).toBe('http://decks.test/3?spot_grant=x#/3')
  })

  it('sends a deck path with a page that is not digits home', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko), 'GET /api/decks': () => json(200, { decks: [] }) })
    const { router } = await start('/decks/abc/two')
    expect(router.currentRoute.value.path).toBe('/')
  })

  it('goes to the sign-in page when a later call finds the session gone', async () => {
    let signedIn = true
    mockFetch({
      'GET /api/me': () => (signedIn ? json(200, aiko) : apiError(401, 'unauthenticated')),
    })
    const { router } = await start('/')
    expect(router.currentRoute.value.path).toBe('/')
    signedIn = false
    await api.me().catch(() => {})
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(router.currentRoute.value.query).toEqual({})
    expect(currentUser.value).toBeNull()
  })

  it('sends a user who is not an admin from /admin home', async () => {
    const calls = mockFetch({ 'GET /api/me': () => json(200, aiko) })
    const { router } = await start('/admin')
    expect(router.currentRoute.value.path).toBe('/')
    expect(calls.some((c) => c.path.startsWith('/api/admin'))).toBe(false)
  })

  it('opens /admin for an admin', async () => {
    mockFetch({
      'GET /api/me': () => json(200, { id: 1, username: 'root', role: 'admin' }),
      'GET /api/admin/users': () => json(200, { users: [] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    })
    const { router, app } = await start('/admin')
    expect(router.currentRoute.value.path).toBe('/admin')
    expect(app.find('h1').text()).toBe('Admin')
  })

  it('opens /settings for any signed-in user', async () => {
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'GET /api/tokens': () => json(200, { tokens: [] }),
    })
    const { router, app } = await start('/settings')
    expect(router.currentRoute.value.path).toBe('/settings')
    // The page's code loads lazily, which can take longer than a flush.
    await vi.waitFor(() => expect(app.find('h1').text()).toBe('Settings'))
    expect(calls.some((c) => c.path === '/api/tokens')).toBe(true)
  })

  it('sends a visitor to sign in before /settings', async () => {
    mockFetch({ 'GET /api/me': () => apiError(401, 'unauthenticated') })
    const { router } = await start('/settings')
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(router.currentRoute.value.query).toEqual({ next: '/settings' })
  })

  it('sends unknown pages home', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko) })
    const { router } = await start('/no/such/page')
    expect(router.currentRoute.value.path).toBe('/')
  })
})
