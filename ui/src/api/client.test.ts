import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiError, json, mockFetch } from '../test/fetch'
import {
  adminErrorKey,
  api,
  ApiError,
  errorKey,
  mcpClientErrorKey,
  setUnauthenticatedHandler,
  shareErrorKey,
  tokenErrorKey,
} from './client'

describe('api client', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    setUnauthenticatedHandler(() => {})
  })

  it('sends JSON with the same-origin cookie', async () => {
    const calls = mockFetch({ 'POST /api/session': () => new Response(null, { status: 204 }) })
    await api.signIn('aiko', 'pw-12345678')
    expect(calls).toHaveLength(1)
    const { init } = calls[0]!
    expect(init.credentials).toBe('same-origin')
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(JSON.parse(init.body as string)).toEqual({ username: 'aiko', password: 'pw-12345678' })
  })

  it('sends no body or content type without one', async () => {
    const calls = mockFetch({ 'GET /api/me': () => json(200, { id: 1, username: 'aiko', role: 'user' }) })
    expect(await api.me()).toEqual({ id: 1, username: 'aiko', role: 'user' })
    expect(calls[0]!.init.body).toBeUndefined()
    expect(calls[0]!.init.headers).toBeUndefined()
  })

  it('throws the status and code', async () => {
    mockFetch({ 'POST /api/session': () => apiError(429, 'too_many_attempts') })
    const err = await api.signIn('a', 'b').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 429, code: 'too_many_attempts' })
  })

  it('reads a body without the error object as internal', async () => {
    mockFetch({
      'GET /api/me': () => json(400, { error: 'invalid_request' }),
      'GET /api/admin/users': () => json(400, { error: null }),
    })
    await expect(api.me()).rejects.toMatchObject({ status: 400, code: 'internal' })
    await expect(api.listUsers()).rejects.toMatchObject({ status: 400, code: 'internal' })
  })

  it('reads a non-JSON error as internal', async () => {
    mockFetch({ 'GET /api/me': () => new Response('<h1>Bad gateway</h1>', { status: 502 }) })
    await expect(api.me()).rejects.toMatchObject({ status: 502, code: 'internal' })
  })

  it('reads a failed fetch as network', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    await expect(api.me()).rejects.toMatchObject({ status: 0, code: 'network' })
  })

  it('calls the handler when the session is gone, not on a failed sign-in', async () => {
    const handler = vi.fn()
    setUnauthenticatedHandler(handler)
    mockFetch({
      'GET /api/me': () => apiError(401, 'unauthenticated'),
      'POST /api/session': () => apiError(401, 'invalid_credentials'),
    })
    await expect(api.signIn('a', 'b')).rejects.toBeInstanceOf(ApiError)
    expect(handler).not.toHaveBeenCalled()
    await expect(api.me()).rejects.toBeInstanceOf(ApiError)
    expect(handler).toHaveBeenCalledOnce()
  })
})

describe('errorKey', () => {
  it.each([
    [new ApiError(401, 'invalid_credentials'), 'signin.error.failed'],
    [new ApiError(400, 'invalid_request'), 'signin.error.failed'],
    [new ApiError(429, 'too_many_attempts'), 'signin.error.throttled'],
    [new ApiError(500, 'internal'), 'error.generic'],
    [new ApiError(0, 'network'), 'error.generic'],
    [new Error('boom'), 'error.generic'],
  ])('maps %o to %s', (err, key) => {
    expect(errorKey(err)).toBe(key)
  })
})

describe('admin api', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists users and groups and calls the member paths', async () => {
    const calls = mockFetch({
      'GET /api/admin/users': () => json(200, { users: [{ id: 1, username: 'root', role: 'admin' }] }),
      'GET /api/admin/groups': () => json(200, { groups: [{ id: 3, name: 'Design', members: [] }] }),
      'POST /api/admin/users': () => json(201, { id: 2, username: 'aiko', role: 'user' }),
      'PUT /api/admin/groups/3/members/2': () => new Response(null, { status: 204 }),
      'DELETE /api/admin/groups/3/members/2': () => new Response(null, { status: 204 }),
    })
    expect(await api.listUsers()).toEqual([{ id: 1, username: 'root', role: 'admin' }])
    expect(await api.listGroups()).toEqual([{ id: 3, name: 'Design', members: [] }])
    await api.createUser('aiko', 'aiko-password', 'user')
    expect(JSON.parse(calls[2]!.init.body as string)).toEqual({
      username: 'aiko',
      password: 'aiko-password',
      role: 'user',
    })
    await api.addMember(3, 2)
    await api.removeMember(3, 2)
    expect(calls.map((c) => c.init.body)).toEqual([undefined, undefined, calls[2]!.init.body, undefined, undefined])
  })

  it.each([
    ['username_taken', 'admin.error.username_taken'],
    ['invalid_username', 'admin.error.invalid_username'],
    ['invalid_password', 'admin.error.invalid_password'],
    ['group_name_taken', 'admin.error.group_name_taken'],
    ['invalid_group_name', 'admin.error.invalid_group_name'],
    ['last_admin', 'admin.error.last_admin'],
    ['forbidden', 'admin.error.forbidden'],
    ['not_found', 'admin.error.not_found'],
    ['idp_group', 'admin.error.idp_group'],
    ['internal', 'error.generic'],
    ['network', 'error.generic'],
  ])('maps %s to %s', (code, key) => {
    expect(adminErrorKey(new ApiError(400, code))).toBe(key)
  })

  it('maps anything else to the generic message', () => {
    expect(adminErrorKey(new Error('boom'))).toBe('error.generic')
  })

  it('asks for the weekly usage, the server\'s default weeks or as many as given', async () => {
    const week = {
      week: '2026-W48',
      start: '2026-11-23',
      decksPublished: 1,
      decksOpened: 3,
      operations: 4,
      aiClientOperationShare: 0.25,
      counts: {
        publish: { screen: 0, cli: 1, mcp: 0 },
        open: { screen: 3, cli: 0, mcp: 0 },
        search: { screen: 0, cli: 0, mcp: 0 },
        visibility: { screen: 0, cli: 0, mcp: 0 },
        restore: { screen: 0, cli: 0, mcp: 0 },
        delete: { screen: 0, cli: 0, mcp: 0 },
      },
    }
    const calls = mockFetch({
      'GET /api/admin/kpis': () => json(200, { weeks: [week] }),
      'GET /api/admin/kpis?weeks=4': () => json(200, { weeks: [{ ...week, aiClientOperationShare: null }] }),
      'GET /api/admin/kpis?weeks=0': () => apiError(400, 'invalid_request'),
    })
    expect(await api.getKpis()).toEqual([week])
    expect((await api.getKpis(4))[0]!.aiClientOperationShare).toBeNull()
    await expect(api.getKpis(0)).rejects.toMatchObject({ status: 400, code: 'invalid_request' })
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'GET /api/admin/kpis',
      'GET /api/admin/kpis?weeks=4',
      'GET /api/admin/kpis?weeks=0',
    ])
  })
})

describe('token api', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists, creates and revokes tokens', async () => {
    const token = { id: 7, name: 'laptop', createdAt: '2026-11-30T09:12:00Z' }
    const calls = mockFetch({
      'GET /api/tokens': () => json(200, { tokens: [token] }),
      'POST /api/tokens': () => json(201, { ...token, token: 'ssp_x' }),
      'DELETE /api/tokens/7': () => new Response(null, { status: 204 }),
    })
    expect(await api.listTokens()).toEqual([token])
    expect(await api.createToken('laptop')).toEqual({ ...token, token: 'ssp_x' })
    expect(JSON.parse(calls[1]!.init.body as string)).toEqual({ name: 'laptop' })
    expect(await api.revokeToken(7)).toBeUndefined()
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'GET /api/tokens',
      'POST /api/tokens',
      'DELETE /api/tokens/7',
    ])
  })

  it.each([
    ['invalid_token_name', 'settings.error.invalid_token_name'],
    ['not_found', 'settings.error.not_found'],
    ['username_taken', 'error.generic'],
    ['internal', 'error.generic'],
  ])('maps %s to %s', (code, key) => {
    expect(tokenErrorKey(new ApiError(400, code))).toBe(key)
  })

  it('maps anything else to the generic message', () => {
    expect(tokenErrorKey(new Error('boom'))).toBe('error.generic')
  })
})

describe('mcp client api', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists and revokes MCP clients', async () => {
    const client = { id: 'c_7f3a9e', name: 'formica-playbook', approvedAt: '2026-11-30T09:12:00Z' }
    const calls = mockFetch({
      'GET /api/oauth/clients': () => json(200, { clients: [client] }),
      'DELETE /api/oauth/clients/c_7f3a9e': () => new Response(null, { status: 204 }),
    })
    expect(await api.listMcpClients()).toEqual([client])
    expect(await api.revokeMcpClient('c_7f3a9e')).toBeUndefined()
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'GET /api/oauth/clients',
      'DELETE /api/oauth/clients/c_7f3a9e',
    ])
    expect(calls[1]!.init.body).toBeUndefined()
  })

  it('escapes the id in the path', async () => {
    const calls = mockFetch({
      'DELETE /api/oauth/clients/a%2Fb%3Fc%3Dd%23e': () => new Response(null, { status: 204 }),
    })
    await api.revokeMcpClient('a/b?c=d#e')
    expect(calls.map((c) => c.path)).toEqual(['/api/oauth/clients/a%2Fb%3Fc%3Dd%23e'])
  })

  it('throws not_found when the client is already gone', async () => {
    mockFetch({ 'DELETE /api/oauth/clients/c_gone': () => apiError(404, 'not_found') })
    const err = await api.revokeMcpClient('c_gone').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 404, code: 'not_found' })
  })

  it.each([
    ['not_found', 'settings.mcp.error.not_found'],
    ['invalid_token_name', 'error.generic'],
    ['internal', 'error.generic'],
  ])('maps %s to %s', (code, key) => {
    expect(mcpClientErrorKey(new ApiError(400, code))).toBe(key)
  })

  it('maps anything else to the generic message', () => {
    expect(mcpClientErrorKey(new Error('boom'))).toBe('error.generic')
  })
})

describe('deck api', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('asks for a deck\'s stats with only the parts of the query given', async () => {
    const stats = {
      total: 2,
      days: [{ date: '2026-11-30', opens: 2 }],
      recent: [
        { openedAt: '2026-11-30T09:12:00Z', version: 2, openedBy: 'ben' },
        { openedAt: '2026-11-30T08:00:00Z', version: 1 },
      ],
    }
    const calls = mockFetch({
      'GET /api/decks/a%2Fb/stats': () => json(200, stats),
      'GET /api/decks/a%2Fb/stats?tz=-300': () => json(200, stats),
      'GET /api/decks/a%2Fb/stats?version=2&excludeOwn=1&tz=540': () => json(200, stats),
    })
    expect(await api.getDeckStats('a/b')).toEqual(stats)
    await api.getDeckStats('a/b', { excludeOwn: false, tz: -300 })
    await api.getDeckStats('a/b', { version: 2, excludeOwn: true, tz: 540 })
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'GET /api/decks/a%2Fb/stats',
      'GET /api/decks/a%2Fb/stats?tz=-300',
      'GET /api/decks/a%2Fb/stats?version=2&excludeOwn=1&tz=540',
    ])
  })

  it('lists decks and gets one with its frame URL', async () => {
    const deck = { id: 'a1b2', name: 'q4', title: 'Q4 plan', tags: ['sales'], url: '/decks/a1b2', updatedAt: '2026-11-30T09:12:00Z' }
    const frameUrl = 'http://127.0.0.1:3001/?spot_grant=g'
    const calls = mockFetch({
      'GET /api/decks': () => json(200, { decks: [deck] }),
      'GET /api/decks/a1b2': () => json(200, { ...deck, frameUrl }),
    })
    expect(await api.listDecks()).toEqual([deck])
    expect(await api.getDeck('a1b2')).toEqual({ ...deck, frameUrl })
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual(['GET /api/decks', 'GET /api/decks/a1b2'])
  })

  it('searches with only the parts of the query that are given', async () => {
    const hit = { id: 'a1b2', name: 'q4', title: 'Q4 plan', tags: ['導入'], url: '/decks/a1b2', updatedAt: '2026-11-30T09:12:00Z', snippet: '… plan' }
    const found = () => json(200, { decks: [hit] })
    const calls = mockFetch({
      'GET /api/decks': () => json(200, { decks: [] }),
      'GET /api/decks?q=q4+plan': found,
      'GET /api/decks?tag=%E5%B0%8E%E5%85%A5': found,
      'GET /api/decks?q=a%26tag%3Db+%23c&tag=x%2Fy': found,
    })
    expect(await api.searchDecks({ q: 'q4 plan' })).toEqual([hit])
    expect(await api.searchDecks({ q: '', tag: '導入' })).toEqual([hit])
    expect(await api.searchDecks({ q: 'a&tag=b #c', tag: 'x/y' })).toEqual([hit])
    expect(await api.searchDecks({ q: '  ', tag: '' })).toEqual([])
    expect(await api.searchDecks({})).toEqual([])
    expect(calls.map((c) => c.path)).toEqual([
      '/api/decks?q=q4+plan',
      '/api/decks?tag=%E5%B0%8E%E5%85%A5',
      '/api/decks?q=a%26tag%3Db+%23c&tag=x%2Fy',
      '/api/decks',
      '/api/decks',
    ])
  })

  it('escapes the id in the path', async () => {
    const calls = mockFetch({})
    await expect(api.getDeck('../me')).rejects.toBeInstanceOf(ApiError)
    expect(calls[0]!.path).toBe('/api/decks/..%2Fme')
  })
})

describe('version api', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists versions, gets one, and rolls back, with the id escaped', async () => {
    const version = { version: 2, title: 'Q4', publishedAt: '2026-11-30T09:12:00Z', url: '/decks/a%2Fb/versions/2', latest: true }
    const deck = { id: 'a/b', name: 'q4', title: 'Q4', tags: [], url: '/decks/a%2Fb', updatedAt: '2026-11-30T09:12:00Z', version: 3 }
    const calls = mockFetch({
      'GET /api/decks/a%2Fb/versions': () => json(200, { versions: [version] }),
      'GET /api/decks/a%2Fb/versions/2': () => json(200, { ...deck, version: 2, latestVersion: 3, frameUrl: 'f' }),
      'POST /api/decks/a%2Fb/rollback': () => json(201, deck),
      'POST /api/decks/x/rollback': () => apiError(400, 'invalid_version'),
    })
    expect(await api.listVersions('a/b')).toEqual([version])
    expect(await api.getVersion('a/b', 2)).toMatchObject({ version: 2, latestVersion: 3 })
    expect(await api.rollback('a/b', 2)).toEqual(deck)
    expect(JSON.parse(calls[2]!.init.body as string)).toEqual({ version: 2 })
    const err = await api.rollback('x', 9).catch((e: unknown) => e)
    expect(shareErrorKey(err)).toBe('share.error.invalid_version')
  })
})

describe('share api', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('gets and sets a deck\'s visibility and lists the caller\'s groups', async () => {
    const sales = { id: 1, name: 'Sales', source: 'local' }
    const calls = mockFetch({
      'GET /api/decks/a1b2/visibility': () => json(200, { level: 'private', groups: [] }),
      'PUT /api/decks/a1b2/visibility': () => json(200, { level: 'groups', groups: [sales] }),
      'GET /api/me/groups': () => json(200, { groups: [sales] }),
    })
    expect(await api.getVisibility('a1b2')).toEqual({ level: 'private', groups: [] })
    expect(await api.setVisibility('a1b2', 'groups', [1])).toEqual({ level: 'groups', groups: [sales] })
    expect(JSON.parse(calls[1]!.init.body as string)).toEqual({ level: 'groups', groups: [1] })
    await api.setVisibility('a1b2', 'public')
    expect(JSON.parse(calls[2]!.init.body as string)).toEqual({ level: 'public', groups: [] })
    expect(await api.myGroups()).toEqual([sales])
  })

  it('lists, creates and revokes share links, and opens a shared deck', async () => {
    const link = { id: 3, version: 'latest', createdAt: '2026-12-01T10:00:00Z', expiresAt: '2026-12-08T10:00:00Z' }
    const shared = { title: 'Q4', tags: [], updatedAt: '2026-11-30T09:12:00Z', expiresAt: link.expiresAt, frameUrl: 'http://127.0.0.1:3001/?spot_grant=g' }
    const calls = mockFetch({
      'GET /api/decks/a1b2/links': () => json(200, { links: [link] }),
      'POST /api/decks/a1b2/links': () => json(201, { ...link, url: 'http://localhost:8080/s/tok' }),
      'DELETE /api/decks/a1b2/links/3': () => new Response(null, { status: 204 }),
      'GET /api/shared/tok': () => json(200, shared),
    })
    expect(await api.listLinks('a1b2')).toEqual([link])
    expect(await api.createLink('a1b2', 3600, 'latest')).toEqual({ ...link, url: 'http://localhost:8080/s/tok' })
    expect(JSON.parse(calls[1]!.init.body as string)).toEqual({ expiresIn: 3600, version: 'latest' })
    expect(await api.revokeLink('a1b2', 3)).toBeUndefined()
    expect(await api.getShared('tok')).toEqual(shared)
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'GET /api/decks/a1b2/links',
      'POST /api/decks/a1b2/links',
      'DELETE /api/decks/a1b2/links/3',
      'GET /api/shared/tok',
    ])
  })

  it('deletes a deck, with the id escaped in the path', async () => {
    const calls = mockFetch({
      'DELETE /api/decks/a1b2': () => new Response(null, { status: 204 }),
      'DELETE /api/decks/..%2Fme%3Fx%23y': () => new Response(null, { status: 204 }),
      'DELETE /api/decks/gone': () => apiError(404, 'not_found'),
    })
    expect(await api.deleteDeck('a1b2')).toBeUndefined()
    expect(await api.deleteDeck('../me?x#y')).toBeUndefined()
    await expect(api.deleteDeck('gone')).rejects.toMatchObject({ status: 404, code: 'not_found' })
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'DELETE /api/decks/a1b2',
      'DELETE /api/decks/..%2Fme%3Fx%23y',
      'DELETE /api/decks/gone',
    ])
    expect(calls[0]!.init.body).toBeUndefined()
    expect(calls[0]!.init.credentials).toBe('same-origin')
  })

  it('escapes the id and the token in the path', async () => {
    const calls = mockFetch({})
    await expect(api.listLinks('../me')).rejects.toBeInstanceOf(ApiError)
    await expect(api.getShared('a/b')).rejects.toBeInstanceOf(ApiError)
    expect(calls.map((c) => c.path)).toEqual(['/api/decks/..%2Fme/links', '/api/shared/a%2Fb'])
  })

  it.each([
    ['invalid_groups', 'share.error.invalid_groups'],
    ['invalid_expiry', 'share.error.invalid_expiry'],
    ['invalid_visibility', 'error.generic'],
    ['not_found', 'error.generic'],
  ])('maps %s to %s', (code, key) => {
    expect(shareErrorKey(new ApiError(400, code))).toBe(key)
  })

  it('maps anything else to the generic message', () => {
    expect(shareErrorKey(new Error('boom'))).toBe('error.generic')
  })
})
