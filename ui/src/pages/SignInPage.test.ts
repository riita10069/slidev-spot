import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { json, mockFetch } from '../test/fetch'

async function signInPage(path = '/signin') {
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] } })
  await router.push(path)
  await flushPromises()
  return { router, app }
}

async function send(app: Awaited<ReturnType<typeof signInPage>>['app'], user: string, pass: string) {
  await app.get('#signin-username').setValue(user)
  await app.get('#signin-password').setValue(pass)
  await app.get('form').trigger('submit')
  await flushPromises()
}

describe('SignInPage', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
    currentUser.value = null
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
  })

  it('shows the product name and the form', async () => {
    mockFetch({})
    const { app } = await signInPage()
    expect(app.text()).toContain('slidev-spot')
    expect(app.get('h1').text()).toBe('Sign in')
  })

  it('shows one message whichever field was wrong', async () => {
    mockFetch({ 'POST /api/session': () => json(401, { error: 'invalid_credentials' }) })
    const { router, app } = await signInPage()
    await send(app, 'nobody', 'pw-12345678')
    const first = app.get('[role="alert"]').text()
    await send(app, 'admin', 'wrong-password')
    expect(app.get('[role="alert"]').text()).toBe(first)
    expect(first).toBe('The username or password is incorrect.')
    expect(first.toLowerCase()).not.toMatch(/not found|unknown user|wrong password/)
    expect(router.currentRoute.value.path).toBe('/signin')
  })

  it('says to wait when throttled', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ 'POST /api/session': () => json(429, { error: 'too_many_attempts' }) })
    const { app } = await signInPage()
    await send(app, 'admin', 'pw-12345678')
    expect(app.get('[role="alert"]').text()).toBe(
      '試行が多すぎます。しばらくしてからもう一度お試しください。',
    )
  })

  it('goes home after signing in', async () => {
    let signedIn = false
    const calls = mockFetch({
      'POST /api/session': () => {
        signedIn = true
        return new Response(null, { status: 204 })
      },
      'GET /api/me': () =>
        signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : json(401, { error: 'unauthenticated' }),
    })
    const { router, app } = await signInPage()
    await send(app, 'admin', 'pw-12345678')
    expect(router.currentRoute.value.path).toBe('/')
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['POST /api/session', 'GET /api/me'])
    expect(app.text()).toContain('admin')
    expect(app.find('form').exists()).toBe(false)
  })

  it('goes on to the page that asked for the sign-in', async () => {
    let signedIn = false
    mockFetch({
      'POST /api/session': () => {
        signedIn = true
        return new Response(null, { status: 204 })
      },
      'GET /api/me': () =>
        signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : json(401, { error: 'unauthenticated' }),
      'GET /api/admin/users': () => json(200, { users: [] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    })
    const { router, app } = await signInPage('/signin?next=%2Fadmin')
    await send(app, 'admin', 'pw-12345678')
    // The admin page's code loads lazily, which can take longer than a flush.
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe('/admin'))
  })

  it.each(['//evil.example/x', '/\\evil.example', 'https://evil.example', 'admin'])(
    'goes home for a next of %s, which is not a page of this app',
    async (next) => {
      let signedIn = false
      mockFetch({
        'POST /api/session': () => {
          signedIn = true
          return new Response(null, { status: 204 })
        },
        'GET /api/me': () =>
          signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : json(401, { error: 'unauthenticated' }),
      })
      const { router, app } = await signInPage(`/signin?next=${encodeURIComponent(next)}`)
      await send(app, 'admin', 'pw-12345678')
      expect(router.currentRoute.value.fullPath).toBe('/')
    },
  )
})
