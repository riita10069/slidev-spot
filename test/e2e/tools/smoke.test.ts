import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { test } from 'node:test'
import { gunzipSync } from 'node:zlib'

import { type Fetch, fixtureDir, main } from './smoke.ts'

const app = 'http://localhost:3000'
const decks = 'http://localhost:3001'
// Made at test time, so that no secret-looking value is committed. The
// tests check that none of them reaches any output.
const password = `pw-${randomBytes(8).toString('hex')}`
const token = `ssp_${randomBytes(16).toString('hex')}`
const sessionValue = randomBytes(8).toString('hex')
const cookie = `spot_session=${sessionValue}`
const grant = randomBytes(8).toString('hex')
const secrets = [password, token, sessionValue, grant]

interface Call {
  method: string
  url: URL
  headers: Record<string, string>
  body: unknown
}

type Handler = (call: Call) => Response | Promise<Response>

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const html = (body: string, status = 200) => new Response(body, { status, headers: { 'Content-Type': 'text/html; charset=utf-8' } })
const noContent = () => new Response(null, { status: 204 })
const refused = () => {
  const code = Object.assign(new Error('connect ECONNREFUSED 127.0.0.1:3000'), { code: 'ECONNREFUSED' })
  return Promise.reject(new TypeError('fetch failed', { cause: code }))
}

// A product that passes every step; overrides replace the answer of one
// "<METHOD> <origin><path>" (the query left out).
function product(overrides: Record<string, Handler> = {}): { fetch: Fetch; calls: Call[] } {
  const calls: Call[] = []
  const handlers: Record<string, Handler> = {
    // Signed out, / sends the browser to the sign-in page, as the server does.
    [`GET ${app}/`]: () => new Response(null, { status: 302, headers: { Location: '/signin' } }),
    [`GET ${app}/signin`]: () => html('<!doctype html><html><body><div id="app"></div></body></html>'),
    [`POST ${app}/api/session`]: () => new Response(null, { status: 204, headers: { 'Set-Cookie': `${cookie}; Path=/; HttpOnly; SameSite=Lax` } }),
    [`POST ${app}/api/tokens`]: () => json(201, { id: 7, name: 'smoke', createdAt: '2025-01-01T00:00:00Z', token }),
    [`GET ${app}/api/decks`]: () => json(200, { decks: [] }),
    [`POST ${app}/api/decks`]: () => json(201, { id: '0123456789abcdef', name: 'smoke', version: 1 }),
    // frameUrl names another origin than the argument: the check must use
    // the argument's.
    [`GET ${app}/api/decks/0123456789abcdef`]: () => json(200, { id: '0123456789abcdef', frameUrl: `http://127.0.0.1:4001/?spot_grant=${grant}` }),
    [`GET ${decks}/`]: () => html('<h1>Welcome aboard</h1>'),
    [`DELETE ${app}/api/decks/0123456789abcdef`]: noContent,
    [`DELETE ${app}/api/tokens/7`]: noContent,
    [`DELETE ${app}/api/session`]: noContent,
    ...overrides,
  }
  const fetch: Fetch = async (input, init) => {
    const call: Call = { method: init.method ?? 'GET', url: input, headers: (init.headers ?? {}) as Record<string, string>, body: init.body }
    calls.push(call)
    assert.equal(init.redirect, 'manual')
    assert.ok(init.signal instanceof AbortSignal)
    const handler = handlers[`${call.method} ${input.origin}${input.pathname}`]
    return handler === undefined ? json(404, { error: { code: 'not_found' } }) : handler(call)
  }
  return { fetch, calls }
}

async function run(f: Fetch, env: Record<string, string | undefined> = { ADMIN_PASSWORD: password }, argv = [app, decks]) {
  const stdout: string[] = []
  const stderr: string[] = []
  const status = await main({ argv, env, fetch: f, stdout: (l) => stdout.push(l), stderr: (l) => stderr.push(l) })
  for (const line of [...stdout, ...stderr]) {
    for (const s of secrets) assert.ok(!line.includes(s), `a line shows a secret: ${line}`)
  }
  return { status, stdout, stderr }
}

// A failed run: status 1 and exactly the one line on stderr.
async function fails(f: Fetch, line: string) {
  const r = await run(f)
  assert.equal(r.status, 1)
  assert.deepEqual(r.stderr, [line])
  return r
}

const cleanedUp = (calls: Call[]) => calls.filter((c) => c.method === 'DELETE').map((c) => c.url.pathname)

test('a working product passes every step and the requests carry what the server needs', async () => {
  const { fetch, calls } = product()
  const r = await run(fetch)
  assert.equal(r.status, 0)
  assert.deepEqual(r.stderr, [])
  assert.deepEqual(
    r.stdout.map((l) => /^smoke: ok ([^:]+):/.exec(l)?.[1]),
    ['app', 'sign-in as admin', 'create a token', 'list decks', 'publish', 'read the deck', 'deck origin', 'clean up'],
  )
  assert.equal(r.stdout[0], `smoke: ok app: GET ${app}/ serves the UI via /signin`)
  assert.deepEqual(
    calls.map((c) => `${c.method} ${c.url.origin}${c.url.pathname}`),
    [
      `GET ${app}/`,
      `GET ${app}/signin`,
      `POST ${app}/api/session`,
      `POST ${app}/api/tokens`,
      `GET ${app}/api/decks`,
      `POST ${app}/api/decks`,
      `GET ${app}/api/decks/0123456789abcdef`,
      `GET ${decks}/`,
      `DELETE ${app}/api/decks/0123456789abcdef`,
      `DELETE ${app}/api/tokens/7`,
      `DELETE ${app}/api/session`,
    ],
  )
  const [, , session, tokens, list, publish, read, frame, delDeck, delToken, signOut] = calls as [Call, ...Call[]]

  assert.equal(session!.headers['Content-Type'], 'application/json')
  assert.equal(session!.headers.Origin, app)
  assert.deepEqual(JSON.parse(session!.body as string), { username: 'admin', password })

  assert.equal(tokens!.headers.Cookie, cookie)
  assert.equal(tokens!.headers.Origin, app)
  assert.equal(tokens!.headers['Content-Type'], 'application/json')
  assert.match((JSON.parse(tokens!.body as string) as { name: string }).name, /^smoke-[0-9a-f]+$/)

  for (const c of [list!, publish!, read!, delDeck!]) {
    assert.equal(c.headers.Authorization, `Bearer ${token}`)
    assert.equal(c.headers.Cookie, undefined)
  }
  const form = publish!.body as FormData
  assert.ok(form instanceof FormData)
  assert.match(form.get('name') as string, /^smoke-[0-9a-f]+$/)
  const slides = form.get('slides') as File
  assert.equal(slides.name, 'slides.md')
  assert.deepEqual(Buffer.from(await slides.arrayBuffer()), readFileSync(join(fixtureDir, 'slides.md')))
  const dist = form.get('dist') as File
  assert.equal(dist.name, 'dist.tgz')
  assert.equal(dist.type, 'application/gzip')
  const tar = gunzipSync(Buffer.from(await dist.arrayBuffer()))
  assert.equal(tar.subarray(0, 100).toString('utf8').replace(/\0+$/, ''), 'index.html')
  assert.equal(tar.subarray(156, 157).toString(), '0')
  assert.equal(tar.subarray(257, 263).toString(), 'ustar\0')
  const index = readFileSync(join(fixtureDir, 'dist', 'index.html'))
  assert.equal(parseInt(tar.subarray(124, 135).toString(), 8), index.length)
  assert.deepEqual(tar.subarray(512, 512 + index.length), index)
  let sum = 0
  for (const [i, b] of tar.subarray(0, 512).entries()) sum += i >= 148 && i < 156 ? 32 : b
  assert.equal(parseInt(tar.subarray(148, 155).toString(), 8), sum)

  // The deck origin of the argument, with frameUrl's path and grant.
  assert.equal(frame!.url.href, `${decks}/?spot_grant=${grant}`)
  for (const c of [delToken!, signOut!]) {
    assert.equal(c.headers.Cookie, cookie)
    assert.equal(c.headers.Origin, app)
  }
})

test('an unreachable app fails the first step with the error code only', async () => {
  const { fetch, calls } = product({ [`GET ${app}/`]: refused })
  await fails(fetch, `smoke: app: GET ${app}/ failed: ECONNREFUSED`)
  assert.equal(calls.length, 1)
})

test('a request that times out says so', async () => {
  const { fetch } = product({ [`GET ${app}/`]: () => Promise.reject(new DOMException('The operation was aborted due to timeout', 'TimeoutError')) })
  await fails(fetch, `smoke: app: GET ${app}/ failed: timed out`)
})

test('/ without the UI fails', async () => {
  const { fetch } = product({ [`GET ${app}/`]: () => html('<html><body>It works!</body></html>') })
  await fails(fetch, `smoke: app: GET ${app}/ answered 200 without the UI's <div id="app">`)
  const { fetch: signIn } = product({ [`GET ${app}/signin`]: () => html('<html><body>It works!</body></html>') })
  await fails(signIn, `smoke: app: GET ${app}/signin answered 200 without the UI's <div id="app">`)
  const { fetch: notHtml } = product({ [`GET ${app}/`]: () => json(200, { ok: true }) })
  await fails(notHtml, `smoke: app: GET ${app}/ answered 200 not as text/html`)
  const { fetch: missing } = product({ [`GET ${app}/`]: () => html('not found', 404) })
  await fails(missing, `smoke: app: GET ${app}/ answered 404`)
})

test('a signed-in UI at / is served without a redirect', async () => {
  const { fetch, calls } = product({ [`GET ${app}/`]: () => html('<div id="app"></div>') })
  const r = await run(fetch)
  assert.equal(r.status, 0)
  assert.equal(r.stdout[0], `smoke: ok app: GET ${app}/ serves the UI`)
  assert.equal(calls[1]!.url.pathname, '/api/session')
})

test('a redirect away from the app is not followed', async () => {
  for (const location of ['http://evil.example/signin', '']) {
    const { fetch, calls } = product({ [`GET ${app}/`]: () => new Response(null, { status: 302, headers: location === '' ? {} : { Location: location } }) })
    await fails(fetch, `smoke: app: GET ${app}/ answered 302 without a Location on the app's origin`)
    assert.equal(calls.length, 1)
  }
})

test('a wrong password fails the sign-in, and nothing needs cleaning up', async () => {
  const { fetch, calls } = product({ [`POST ${app}/api/session`]: () => json(401, { error: { code: 'invalid_credentials', message: 'The username or password is wrong.' } }) })
  await fails(fetch, 'smoke: sign-in as admin: POST /api/session answered 401 invalid_credentials')
  assert.deepEqual(cleanedUp(calls), [])
})

test('a deck list that is not 200 fails, and the token and session are cleaned up', async () => {
  const { fetch, calls } = product({ [`GET ${app}/api/decks`]: () => json(500, { error: { code: 'internal' } }) })
  await fails(fetch, 'smoke: list decks: GET /api/decks answered 500 internal')
  assert.deepEqual(cleanedUp(calls), ['/api/tokens/7', '/api/session'])
})

test('a refused publish fails', async () => {
  const { fetch, calls } = product({ [`POST ${app}/api/decks`]: () => json(400, { error: { code: 'missing_index' } }) })
  await fails(fetch, 'smoke: publish: POST /api/decks answered 400 missing_index')
  assert.deepEqual(cleanedUp(calls), ['/api/tokens/7', '/api/session'])
})

test('a deck that cannot be read, or has no frameUrl, fails and is deleted', async () => {
  for (const [answer, line] of [
    [json(404, { error: { code: 'not_found' } }), 'answered 404 not_found'],
    [json(200, { id: '0123456789abcdef', frameUrl: 'not a url' }), 'answered 200 without a frameUrl'],
  ] as const) {
    const { fetch, calls } = product({ [`GET ${app}/api/decks/0123456789abcdef`]: () => answer })
    await fails(fetch, `smoke: read the deck: GET /api/decks/0123456789abcdef ${line}`)
    assert.deepEqual(cleanedUp(calls), ['/api/decks/0123456789abcdef', '/api/tokens/7', '/api/session'])
    assert.ok(calls.every((c) => c.url.origin === app))
  }
})

test('a sign-in without a cookie and a refused token fail', async () => {
  const { fetch, calls } = product({ [`POST ${app}/api/session`]: noContent })
  await fails(fetch, 'smoke: sign-in as admin: POST /api/session answered 204 without a session cookie')
  assert.deepEqual(cleanedUp(calls), [])
  const { fetch: refusedToken, calls: tokenCalls } = product({ [`POST ${app}/api/tokens`]: () => json(403, { error: { code: 'forbidden' } }) })
  await fails(refusedToken, 'smoke: create a token: POST /api/tokens answered 403 forbidden')
  assert.deepEqual(cleanedUp(tokenCalls), ['/api/session'])
})

test('an unreachable deck origin fails without the grant, and the deck is deleted', async () => {
  const { fetch, calls } = product({ [`GET ${decks}/`]: refused })
  await fails(fetch, `smoke: deck origin: GET ${decks}/ failed: ECONNREFUSED`)
  assert.deepEqual(cleanedUp(calls), ['/api/decks/0123456789abcdef', '/api/tokens/7', '/api/session'])
})

test("frameUrl's path cannot take the grant to another origin", async () => {
  const { fetch, calls } = product({
    [`GET ${app}/api/decks/0123456789abcdef`]: () => json(200, { id: '0123456789abcdef', frameUrl: `http://127.0.0.1:4001//evil.example/x?spot_grant=${grant}` }),
    [`GET ${decks}//evil.example/x`]: () => html('<h1>Welcome aboard</h1>'),
  })
  assert.equal((await run(fetch)).status, 0)
  const frame = calls.find((c) => c.url.search !== '')!
  assert.equal(frame.url.origin, decks)
  assert.equal(frame.url.pathname, '//evil.example/x')
  assert.ok(calls.every((c) => c.url.origin === app || c.url.origin === decks))
})

test('a 201 that lacks part of its answer still has its deck and token deleted', async () => {
  const { fetch, calls } = product({ [`POST ${app}/api/decks`]: () => json(201, { id: '0123456789abcdef' }) })
  await fails(fetch, 'smoke: publish: POST /api/decks answered 201 without an id and a version')
  assert.deepEqual(cleanedUp(calls), ['/api/decks/0123456789abcdef', '/api/tokens/7', '/api/session'])
  const { fetch: noToken, calls: noTokenCalls } = product({ [`POST ${app}/api/tokens`]: () => json(201, { id: 7 }) })
  await fails(noToken, 'smoke: create a token: POST /api/tokens answered 201 without a token and its id')
  assert.deepEqual(cleanedUp(noTokenCalls), ['/api/tokens/7', '/api/session'])
})

test('a deck origin answering 404 fails', async () => {
  const { fetch } = product({ [`GET ${decks}/`]: () => new Response('404 page not found\n', { status: 404, headers: { 'Content-Type': 'text/plain' } }) })
  await fails(fetch, `smoke: deck origin: GET ${decks}/ answered 404`)
})

test("a deck page without the fixture's text fails", async () => {
  const { fetch } = product({ [`GET ${decks}/`]: () => html('<h1>Some other deck</h1>') })
  await fails(fetch, `smoke: deck origin: GET ${decks}/ answered 200 without the fixture's "Welcome aboard"`)
})

test('a failed clean-up after passed checks fails, after every step of it was tried', async () => {
  const { fetch, calls } = product({ [`DELETE ${app}/api/decks/0123456789abcdef`]: () => json(403, { error: { code: 'forbidden' } }) })
  const r = await fails(fetch, 'smoke: clean up: DELETE /api/decks/0123456789abcdef answered 403 forbidden')
  assert.equal(r.stdout.length, 7)
  assert.deepEqual(cleanedUp(calls), ['/api/decks/0123456789abcdef', '/api/tokens/7', '/api/session'])
})

test('a failed clean-up after a failed check is not a second line', async () => {
  const { fetch } = product({ [`GET ${decks}/`]: refused, [`DELETE ${app}/api/session`]: refused })
  await fails(fetch, `smoke: deck origin: GET ${decks}/ failed: ECONNREFUSED`)
})

test('ADMIN_PASSWORD is required and never read from the command line', async () => {
  for (const env of [{}, { ADMIN_PASSWORD: '' }]) {
    const { fetch, calls } = product()
    const r = await run(fetch, env)
    assert.equal(r.status, 2)
    assert.equal(r.stderr.length, 1)
    assert.match(r.stderr[0]!, /^smoke: ADMIN_PASSWORD is not set/)
    assert.equal(calls.length, 0)
  }
  const { fetch, calls } = product()
  const r = await run(fetch, {}, [app, decks, password])
  assert.equal(r.status, 2)
  assert.equal(calls.length, 0)
})

test('ADMIN_USERNAME names the admin', async () => {
  const { fetch, calls } = product()
  assert.equal((await run(fetch, { ADMIN_PASSWORD: password, ADMIN_USERNAME: 'root' })).status, 0)
  assert.equal((JSON.parse(calls[2]!.body as string) as { username: string }).username, 'root')
})

test('anything but two http(s) origins is a usage error', async () => {
  for (const argv of [[], [app], ['', decks], [`${app}/x`, decks], [app, 'localhost:3001'], [app, `${decks}/?a=1`], ['ftp://localhost', decks]]) {
    const { fetch, calls } = product()
    const r = await run(fetch, { ADMIN_PASSWORD: password }, argv)
    assert.equal(r.status, 2, argv.join(' '))
    assert.equal(r.stderr.length, 1)
    assert.match(r.stderr[0]!, /^smoke: usage: /)
    assert.equal(calls.length, 0)
  }
  const { fetch } = product()
  assert.equal((await run(fetch, { ADMIN_PASSWORD: password }, [`${app}/`, `${decks}/`])).status, 0)
})
