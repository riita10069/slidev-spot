import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { apiError, json, mockFetch } from '../test/fetch'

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
    delete document.documentElement.dataset.sso
  })

  it('has no SSO button when the server does not offer SSO', async () => {
    mockFetch({})
    const { app } = await signInPage('/signin?next=%2Fadmin')
    expect(app.find('a.app-button').exists()).toBe(false)
    expect(app.text()).not.toContain('SSO')
    expect(app.find('.divider').exists()).toBe(false)
    expect(app.get('button[type="submit"]').classes()).toContain('variant-primary')
  })

  it('offers SSO first, as a link to the server that carries next', async () => {
    document.documentElement.dataset.sso = 'on'
    const calls = mockFetch({})
    const { app } = await signInPage('/signin?next=%2Fadmin%3Ftab%3Dgroups')
    const sso = app.get('a.app-button')
    expect(sso.text()).toBe('Sign in with SSO')
    expect(sso.attributes('href')).toBe('/auth/oidc/start?next=%2Fadmin%3Ftab%3Dgroups')
    expect(app.get('.divider').text()).toBe('or')
    // The password form stays, below SSO and one step back.
    expect(app.find('#signin-username').exists()).toBe(true)
    expect(app.get('button[type="submit"]').classes()).toContain('variant-secondary')
    // Signed out, the page still asks the server nothing.
    expect(calls).toEqual([])
  })

  it.each(['//evil.example/x', 'https://evil.example', '/signin'])(
    'sends SSO home for a next of %s',
    async (next) => {
      document.documentElement.dataset.sso = 'on'
      mockFetch({})
      const { app } = await signInPage(`/signin?next=${encodeURIComponent(next)}`)
      expect(app.get('a.app-button').attributes('href')).toBe('/auth/oidc/start?next=%2F')
    },
  )

  it('says SSO in Japanese', async () => {
    document.documentElement.lang = 'ja'
    document.documentElement.dataset.sso = 'on'
    mockFetch({})
    const { app } = await signInPage()
    expect(app.get('a.app-button').text()).toBe('SSO でログイン')
    expect(app.get('.divider').text()).toBe('または')
  })

  it.each([
    ['sso_failed', 'Could not sign in with SSO. Try again.'],
    [
      'sso_unavailable',
      'The identity provider is not answering right now. Try again later, or sign in with your username and password.',
    ],
  ])('shows one message for error=%s', async (code, message) => {
    document.documentElement.dataset.sso = 'on'
    mockFetch({})
    const { app } = await signInPage(`/signin?error=${code}`)
    const alerts = app.findAll('[role="alert"]')
    expect(alerts.map((a) => a.text())).toEqual([message])
    // It is not about the fields of the form.
    expect(app.get('#signin-username').attributes('aria-invalid')).toBeUndefined()
  })

  it('shows the SSO error in Japanese', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({})
    const { app } = await signInPage('/signin?error=sso_unavailable')
    expect(app.get('[role="alert"]').text()).toContain('ユーザー名とパスワードでログインしてください')
  })

  it.each(['%3Cscript%3E', 'constructor', '__proto__', 'toString'])(
    'ignores the unknown error code %s',
    async (code) => {
      mockFetch({})
      const { app } = await signInPage(`/signin?error=${code}`)
      expect(app.find('[role="alert"]').exists()).toBe(false)
      expect(app.get('h1').text()).toBe('Sign in')
    },
  )

  it('replaces the SSO error with the form\'s own when the form is sent', async () => {
    document.documentElement.dataset.sso = 'on'
    mockFetch({ 'POST /api/session': () => apiError(401, 'invalid_credentials') })
    const { app } = await signInPage('/signin?error=sso_failed')
    await send(app, 'admin', 'wrong-password')
    expect(app.findAll('[role="alert"]').map((a) => a.text())).toEqual([
      'The username or password is incorrect.',
    ])
  })

  it('shows the product name and the form', async () => {
    mockFetch({})
    const { app } = await signInPage()
    expect(app.text()).toContain('slidev-spot')
    expect(app.get('h1').text()).toBe('Sign in')
  })

  it('shows one message whichever field was wrong', async () => {
    mockFetch({ 'POST /api/session': () => apiError(401, 'invalid_credentials') })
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
    mockFetch({ 'POST /api/session': () => apiError(429, 'too_many_attempts') })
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
        signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : apiError(401, 'unauthenticated'),
      'GET /api/decks': () => json(200, { decks: [] }),
    })
    const { router, app } = await signInPage()
    await send(app, 'admin', 'pw-12345678')
    expect(router.currentRoute.value.path).toBe('/')
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['POST /api/session', 'GET /api/me', 'GET /api/decks'])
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
        signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : apiError(401, 'unauthenticated'),
      'GET /api/admin/users': () => json(200, { users: [] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    })
    const { router, app } = await signInPage('/signin?next=%2Fadmin')
    await send(app, 'admin', 'pw-12345678')
    // The admin page's code loads lazily, which can take longer than a flush.
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe('/admin'))
  })

  it('goes back to an OAuth authorization with a full navigation', async () => {
    let signedIn = false
    mockFetch({
      'POST /api/session': () => {
        signedIn = true
        return new Response(null, { status: 204 })
      },
      'GET /api/me': () =>
        signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : apiError(401, 'unauthenticated'),
    })
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    const next = '/oauth/authorize?response_type=code&client_id=c1&state=s'
    const { router, app } = await signInPage(`/signin?next=${encodeURIComponent(next)}`)
    await send(app, 'admin', 'pw-12345678')
    expect(assign).toHaveBeenCalledExactlyOnceWith(next)
    // The UI's router stays put: the server answers that path.
    expect(router.currentRoute.value.path).toBe('/signin')
  })

  it.each(['//evil.example/oauth/authorize', '/\\evil.example/oauth/authorize'])(
    'does not leave the app for a next of %s',
    async (next) => {
      let signedIn = false
      mockFetch({
        'POST /api/session': () => {
          signedIn = true
          return new Response(null, { status: 204 })
        },
        'GET /api/me': () =>
          signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : apiError(401, 'unauthenticated'),
      })
      const assign = vi.fn()
      vi.stubGlobal('location', { ...window.location, assign })
      const { router, app } = await signInPage(`/signin?next=${encodeURIComponent(next)}`)
      await send(app, 'admin', 'pw-12345678')
      expect(assign).not.toHaveBeenCalled()
      expect(router.currentRoute.value.fullPath).toBe('/')
    },
  )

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
          signedIn ? json(200, { id: 1, username: 'admin', role: 'admin' }) : apiError(401, 'unauthenticated'),
      })
      const { router, app } = await signInPage(`/signin?next=${encodeURIComponent(next)}`)
      await send(app, 'admin', 'pw-12345678')
      expect(router.currentRoute.value.fullPath).toBe('/')
    },
  )
})
