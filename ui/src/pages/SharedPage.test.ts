import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { apiError, json, mockFetch } from '../test/fetch'

const shared = {
  title: 'Cache invalidation design review',
  tags: ['engineering'],
  updatedAt: '2026-12-01T10:00:00Z',
  expiresAt: '2026-12-08T10:00:00Z',
  frameUrl: 'http://127.0.0.1:3001/?spot_grant=link',
}

async function open(to: string) {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] }, attachTo: document.body })
  await router.push(to)
  await flushPromises()
  return { router, app }
}

describe('SharedPage', () => {
  beforeEach(() => {
    currentUser.value = null
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('frames the deck of a live link signed out, with when the link ends', async () => {
    const calls = mockFetch({ 'GET /api/shared/tok-1': () => json(200, shared) })
    const { app } = await open('/s/tok-1')
    expect(app.get('h1').text()).toBe(shared.title)
    expect(app.get('iframe').attributes('src')).toBe(shared.frameUrl)
    expect(app.get('.expires time').attributes('datetime')).toBe(shared.expiresAt)
    expect(app.get('.expires').text()).toMatch(/^Shared with you through a link, open until /)
    // Nothing for the signed-in: no Share, no user menu, no tags to Home.
    expect(app.find('button.share-open').exists()).toBe(false)
    expect(app.find('.user-menu').exists()).toBe(false)
    expect(app.find('.tag-list').exists()).toBe(false)
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['GET /api/shared/tok-1'])
  })

  it('says only that the link opens nothing when it is unknown, expired or revoked', async () => {
    mockFetch({ 'GET /api/shared/gone': () => apiError(404, 'not_found') })
    const { router, app } = await open('/s/gone')
    expect(router.currentRoute.value.path).toBe('/s/gone')
    expect(app.get('h1').text()).toBe('This link does not open a deck')
    expect(app.find('iframe').exists()).toBe(false)
  })

  it('offers a retry when it fails', async () => {
    let fail = true
    mockFetch({ 'GET /api/shared/tok-1': () => (fail ? apiError(500, 'internal') : json(200, shared)) })
    const { app } = await open('/s/tok-1')
    expect(app.get('[role="alert"]').text()).toBe('Could not open this deck.')
    fail = false
    await app.get('button.retry').trigger('click')
    await flushPromises()
    expect(app.get('iframe').attributes('src')).toBe(shared.frameUrl)
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ 'GET /api/shared/gone': () => apiError(404, 'not_found') })
    const { app } = await open('/s/gone')
    expect(app.get('h1').text()).toBe('このリンクでは資料を開けません')
  })
})
