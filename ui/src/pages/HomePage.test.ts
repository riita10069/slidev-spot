import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { apiError, json, mockFetch } from '../test/fetch'

const aiko = { id: 2, username: 'aiko', role: 'user' }
const root = { id: 1, username: 'root', role: 'admin' }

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

  it('shows the product name, the user and the English empty state', async () => {
    document.documentElement.lang = 'en'
    mockFetch({ 'GET /api/me': () => json(200, aiko) })
    const { app } = await home()
    expect(app.find('header').text()).toContain('slidev-spot')
    expect(app.find('header').text()).toContain('aiko')
    expect(app.find('header').text()).toContain('Sign out')
    expect(app.find('h1').text()).toBe('Decks')
    expect(app.find('h2').text()).toBe('No decks yet')
    expect(app.text()).toContain('Publish a Slidev deck from your terminal')
    expect(app.find('code').text()).toContain('npx slidev-spot publish')
  })

  it('shows the Japanese empty state when lang is ja', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ 'GET /api/me': () => json(200, aiko) })
    const { app } = await home()
    expect(app.find('header').text()).toContain('ログアウト')
    expect(app.find('h1').text()).toBe('資料')
    expect(app.find('h2').text()).toBe('まだ資料がありません')
    expect(app.text()).toContain('ターミナルから Slidev の資料を置く')
  })

  it('links admins, and only admins, to /admin', async () => {
    mockFetch({ 'GET /api/me': () => json(200, aiko) })
    expect((await home()).app.find('a[href="/admin"]').exists()).toBe(false)
    vi.unstubAllGlobals()
    mockFetch({ 'GET /api/me': () => json(200, root) })
    expect((await home()).app.find('a[href="/admin"]').exists()).toBe(true)
  })

  it('signs out and goes to the sign-in page', async () => {
    document.documentElement.lang = 'en'
    const calls = mockFetch({
      'GET /api/me': () => json(200, aiko),
      'DELETE /api/session': () => new Response(null, { status: 204 }),
    })
    const { router, app } = await home()
    await app.get('header button').trigger('click')
    await flushPromises()
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['GET /api/me', 'DELETE /api/session'])
    expect(router.currentRoute.value.path).toBe('/signin')
    expect(currentUser.value).toBeNull()
  })

  it('stays and says so when signing out fails', async () => {
    document.documentElement.lang = 'en'
    mockFetch({
      'GET /api/me': () => json(200, aiko),
      'DELETE /api/session': () => apiError(500, 'internal'),
    })
    const { router, app } = await home()
    await app.get('header button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/')
    expect(app.get('[role="alert"]').text()).toBe('Could not sign out. Try again.')
  })
})
