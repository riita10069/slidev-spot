import { afterEach, describe, expect, it, vi } from 'vitest'
import { json, mockFetch } from '../test/fetch'
import { api, ApiError, errorKey, setUnauthenticatedHandler } from './client'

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
    mockFetch({ 'POST /api/session': () => json(429, { error: 'too_many_attempts' }) })
    const err = await api.signIn('a', 'b').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 429, code: 'too_many_attempts' })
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
      'GET /api/me': () => json(401, { error: 'unauthenticated' }),
      'POST /api/session': () => json(401, { error: 'invalid_credentials' }),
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
