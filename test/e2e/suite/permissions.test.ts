// The permission matrix: user B publishes a deck (decks are seen only by
// their owner) with a unique title, body word, tag and file, and every way in
// is tried by every caller who is not B. Each row of `rows` is data — a way
// in, a caller and a check — so a new way in (such as MCP) is a new row.
//
// Every answer and page text is checked for the deck's title, word, tag,
// name and id, after masking the value the caller itself sent (the id in
// /decks/<id>, the word in q=), and a request about the hidden deck must get
// what the same request about a deck that does not exist gets. A failure
// names the way in and the caller.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { before, test } from 'node:test'
import type { BrowserContext, Page } from 'playwright-core'

import { browserTest } from '../harness/browser.ts'
import { leaks, masked } from '../harness/leak.ts'
import {
  api,
  cli,
  eventually,
  fixture,
  newMember,
  p,
  publish,
  revokedToken,
  unique,
  type Auth,
  type Deck,
  type DeckFiles,
  type Member,
} from '../harness/product.ts'

const hex = (n: number) => randomBytes(n).toString('hex')

type Caller = 'user A by cookie' | 'user A by token' | 'signed out' | 'a revoked token'
const everyone: Caller[] = ['user A by cookie', 'user A by token', 'signed out', 'a revoked token']
// The CLI takes a token, never a cookie; signed out, it has none and stops
// before asking the product, which must look the same for any word.
const tokenHolders: Caller[] = ['user A by token', 'signed out', 'a revoked token']

interface World {
  b: Member
  a: Member
  revoked: string
  hidden: { id: string; name: string; title: string; word: string; tag: string; file: string; asset: string }
  // Values no deck has, asked for the same way.
  absent: { id: string; word: string; tag: string }
  secrets: string[]
  // B's frame URL of the hidden deck and the expiry of its grant.
  bFrameUrl: string
  bGrantExpires: number
  // A's decks cookie (name=value), from opening A's own deck.
  aDecksCookie: string
  // A's grant of A's deck, changed to name the hidden deck and B, still
  // with A's signature.
  forged: string
  // B's grant of the hidden deck once it has expired (see untilExpired).
  expired: string
}

let world: World | undefined
const w = (): World => {
  assert.ok(world, 'the world of the matrix was built')
  return world
}

function hiddenDeck(h: World['hidden']): DeckFiles {
  const dir = mkdtempSync(join(tmpdir(), 'slidev-spot-e2e-hidden-'))
  process.on('exit', () => rmSync(dir, { recursive: true, force: true }))
  writeFileSync(join(dir, 'slides.md'), `---\ntitle: ${h.title}\ntags: [${h.tag}]\n---\n\n# ${h.title}\n\nThe codeword is ${h.word}.\n`)
  mkdirSync(join(dir, 'dist', 'assets'), { recursive: true })
  writeFileSync(join(dir, 'dist', 'index.html'), `<!doctype html><title>${h.title}</title><h1>${h.title}</h1><p>${h.word}</p>\n`)
  writeFileSync(join(dir, 'dist', h.file), `${h.title} ${h.word}\n`)
  writeFileSync(join(dir, 'dist', 'assets', h.asset), `console.log(${JSON.stringify(h.word)})\n`)
  return { dir, slides: join(dir, 'slides.md'), dist: join(dir, 'dist') }
}

function grantOf(frameUrl: string): string {
  const g = new URL(frameUrl).searchParams.get('spot_grant')
  assert.ok(g, `${frameUrl} has a spot_grant`)
  return g
}

function payloadOf(grant: string): { d: string; u: number; e: number; n: string } {
  return JSON.parse(Buffer.from(grant.split('.')[0] ?? '', 'base64url').toString('utf8'))
}

before(async () => {
  const b = await newMember('owner-b')
  const titleWord = `mp${hex(4)}`
  const hidden = {
    id: '',
    name: unique('hidden'),
    title: `Merger plan ${titleWord}`,
    word: `cw${hex(4)}`,
    tag: `tg${hex(4)}`,
    file: `notes-${hex(4)}.txt`,
    asset: `app-${hex(4)}.js`,
  }
  const published = await publish({ token: b.token }, hidden.name, hiddenDeck(hidden))
  assert.equal(published.status, 201, 'B publishes the hidden deck')
  hidden.id = published.body.id
  // B's grant first, so it is the first to expire.
  const own = await api<Deck>(`/api/decks/${hidden.id}`, { token: b.token })
  assert.equal(own.status, 200)
  const bFrameUrl = own.body.frameUrl ?? ''

  const a = await newMember('caller-a')
  const aDeck = await publish({ token: a.token }, unique('own'), fixture('onboarding'))
  assert.equal(aDeck.status, 201, "A publishes A's own deck")
  const aOpen = await api<Deck>(`/api/decks/${aDeck.body.id}`, { token: a.token })
  const aGrant = grantOf(aOpen.body.frameUrl ?? '')
  const frame = await fetch(aOpen.body.frameUrl ?? '')
  await frame.body?.cancel()
  assert.equal(frame.status, 200, "A's frame URL opens A's deck")
  const aDecksCookie = frame.headers.getSetCookie().map((c) => c.split(';')[0] ?? '').find((c) => c.startsWith('slidev_spot_decks='))
  assert.ok(aDecksCookie, "opening A's deck sets A's decks cookie")

  const [payload, signature] = aGrant.split('.') as [string, string]
  const forgedPayload = { ...JSON.parse(Buffer.from(payload, 'base64url').toString('utf8')), d: hidden.id, u: b.id }
  const forged = `${Buffer.from(JSON.stringify(forgedPayload)).toString('base64url')}.${signature}`

  world = {
    b,
    a,
    revoked: await revokedToken(a.cookie),
    hidden,
    absent: { id: hex(8), word: `cw${hex(4)}`, tag: `tg${hex(4)}` },
    secrets: [hidden.title, titleWord, hidden.word, hidden.tag, hidden.name, hidden.id],
    bFrameUrl,
    bGrantExpires: payloadOf(grantOf(bFrameUrl)).e,
    aDecksCookie,
    forged,
    expired: grantOf(bFrameUrl),
  }
})

function authOf(c: Caller): Auth {
  switch (c) {
    case 'user A by cookie':
      return { cookie: w().a.cookie }
    case 'user A by token':
      return { token: w().a.token }
    case 'signed out':
      return undefined
    case 'a revoked token':
      return { token: w().revoked }
  }
}

function tokenOf(c: Caller): string {
  const auth = authOf(c)
  return auth !== undefined && 'token' in auth ? auth.token : ''
}

// The caller's credentials as request headers: the app's session cookie, a
// Bearer token, or nothing.
function headersOf(c: Caller): Record<string, string> {
  const auth = authOf(c)
  if (auth === undefined) return {}
  return 'cookie' in auth ? { cookie: auth.cookie } : { authorization: `Bearer ${auth.token}` }
}

function noLeak(what: string, text: string, supplied: string[] = []) {
  const found = leaks(text, w().secrets, supplied)
  assert.deepEqual(found, [], `${what} shows ${found.map((s) => JSON.stringify(s)).join(', ')} of the hidden deck`)
}

const textOf = (body: unknown) => (typeof body === 'string' ? body : JSON.stringify(body))

// --- API ---

async function apiAlone(c: Caller, path: string) {
  const got = await api(path, authOf(c))
  noLeak(`GET ${path} (${got.status})`, textOf(got.body))
}

// The request about the hidden deck answers as the one about a value no
// deck has: the same status, type and body once each sent value is masked.
async function apiPair(c: Caller, path: (v: string) => string, hidden: string, absent: string) {
  const got = await api(path(hidden), authOf(c))
  const other = await api(path(absent), authOf(c))
  noLeak(`GET ${path(hidden)} (${got.status})`, textOf(got.body), [hidden])
  assert.equal(got.status, other.status, `GET ${path(hidden)} answers as GET ${path(absent)}`)
  assert.equal(got.headers.get('content-type'), other.headers.get('content-type'))
  assert.equal(masked(textOf(got.body), hidden), masked(textOf(other.body), absent), `GET ${path(hidden)} has the body of GET ${path(absent)}`)
}

// --- CLI ---

function cliPair(c: Caller, args: (v: string) => string[], hidden: string, absent: string) {
  const got = cli(tokenOf(c), args(hidden))
  const other = cli(tokenOf(c), args(absent))
  const all = `${got.stdout}\n${got.stderr}`
  const what = `slidev-spot ${args(hidden).join(' ')}`
  noLeak(what, all, [hidden])
  assert.equal(got.status, other.status, `${what} exits as for ${absent}`)
  assert.equal(masked(got.stdout, hidden), masked(other.stdout, absent), 'stdout as for a value no deck has')
  assert.equal(masked(got.stderr, hidden), masked(other.stderr, absent), 'stderr as for a value no deck has')
}

// --- App pages ---

async function asBrowser(context: BrowserContext, c: Caller) {
  const auth = authOf(c)
  if (auth === undefined) return
  if ('cookie' in auth) {
    const [name, value] = auth.cookie.split('=') as [string, string]
    await context.addCookies([{ name, value, url: p.appUrl, httpOnly: true, sameSite: 'Lax' }])
  } else {
    await context.setExtraHTTPHeaders({ authorization: `Bearer ${auth.token}` })
  }
}

// Opens path and returns what the page shows once it settled on a result
// (results, an empty state, a missing deck, a deck frame or the sign-in
// form): its address, its text and the HTML of every frame.
async function pageText(page: Page, path: string): Promise<{ url: string; text: string; html: string }> {
  await page.goto(`${p.appUrl}${path}`)
  await eventually(`${path} settles`, async () => {
    const ready = await page.locator('.results:not(.refreshing), .empty-state, .missing, iframe.frame, form').count()
    const loading = await page.locator('.loading').count()
    return ready > 0 && loading === 0 ? true : undefined
  })
  const html = await Promise.all(page.frames().map((f) => f.content().catch(() => '')))
  const url = new URL(page.url())
  return { url: url.pathname + url.search, text: await page.locator('body').innerText(), html: html.join('\n') }
}

async function pageAlone(page: Page, path: string) {
  const got = await pageText(page, path)
  noLeak(`the page ${path}`, `${got.url}\n${got.text}\n${got.html}`)
}

async function pagePair(page: Page, path: (v: string) => string, hidden: string, absent: string) {
  const got = await pageText(page, path(hidden))
  noLeak(`the page ${path(hidden)}`, `${got.url}\n${got.text}\n${got.html}`, [hidden])
  const other = await pageText(page, path(absent))
  assert.equal(masked(got.url, hidden), masked(other.url, absent), `${path(hidden)} ends where ${path(absent)} does`)
  assert.equal(masked(got.text, hidden), masked(other.text, absent), `${path(hidden)} shows what ${path(absent)} shows`)
}

// --- Decks origin ---

interface DecksAnswer {
  status: number
  headers: string[][]
  setCookie: string[]
  body: string
}

async function decksGet(path: string, headers: Record<string, string>): Promise<DecksAnswer> {
  const res = await fetch(`${p.decksUrl}${path}`, { headers, redirect: 'manual' })
  return {
    status: res.status,
    headers: [...res.headers].filter(([k]) => k !== 'date' && k !== 'set-cookie'),
    setCookie: res.headers.getSetCookie(),
    body: await res.text(),
  }
}

// What the decks origin answers for a deck that does not exist: a path no
// deck has, without any cookie or grant.
let missingAnswer: Promise<DecksAnswer> | undefined
const missing = () => (missingAnswer ??= decksGet(`/missing-${hex(4)}.txt`, {}))

// Each path, with the caller's credentials and extra headers, gets exactly
// the missing deck's 404, and no cookie.
async function decksRefuse(c: Caller, paths: string[], extra: { cookie?: string } = {}) {
  const want = await missing()
  assert.equal(want.status, 404)
  for (const path of paths) {
    const headers = headersOf(c)
    if (extra.cookie !== undefined) headers.cookie = headers.cookie ? `${headers.cookie}; ${extra.cookie}` : extra.cookie
    const got = await decksGet(path, headers)
    const what = `the decks origin's ${path.replace(/spot_grant=[^&]+/, 'spot_grant=…')}`
    noLeak(what, `${JSON.stringify(got.headers)}\n${got.setCookie.join('\n')}\n${got.body}`)
    assert.deepEqual(got.setCookie, [], `${what} sets no cookie`)
    assert.deepEqual({ status: got.status, headers: got.headers, body: got.body }, { status: want.status, headers: want.headers, body: want.body }, `${what} answers as a missing deck`)
  }
}

const hiddenFiles = () => [`/${w().hidden.file}`, `/assets/${w().hidden.asset}`]

// Waits until the decks origin no longer takes B's grant of the hidden deck
// (asking it without a cookie, so nothing is exchanged into a browser).
let expiring: Promise<void> | undefined
function untilExpired(): Promise<void> {
  expiring ??= (async () => {
    const left = w().bGrantExpires - Date.now()
    await eventually(
      "B's grant to expire",
      async () => ((await decksGet(`/?spot_grant=${w().expired}`, {})).status === 404 ? true : undefined),
      Math.max(left, 0) + 15_000,
    )
  })()
  return expiring
}

// --- The matrix ---

interface Browsing {
  page: Page
  context: BrowserContext
}

// A row checks one way in as one caller. Page rows run in a fresh browser
// context that holds the caller's credentials: the session cookie, or a
// Bearer header on every request (which opens no page: the pages take only
// the session cookie, so those rows check that a token in a browser is
// signed out).
type Row =
  | { wayIn: string; caller: Caller; page: true; check: (b: Browsing) => Promise<void> }
  | { wayIn: string; caller: Caller; page?: false; check: (c: Caller) => Promise<void> }

function rowsOf(wayIn: string, callers: Caller[], check: (c: Caller) => Promise<void>): Row[] {
  return callers.map((caller) => ({ wayIn, caller, check }))
}

function pageRowsOf(wayIn: string, callers: Caller[], check: (b: Browsing) => Promise<void>): Row[] {
  return callers.map((caller) => ({ wayIn, caller, page: true, check }))
}

const rows: Row[] = [
  // App pages in the browser.
  ...pageRowsOf('the home page /', everyone, ({ page }) => pageAlone(page, '/')),
  ...pageRowsOf('the home page /?q=<word>', everyone, ({ page }) => pagePair(page, (v) => `/?q=${v}`, w().hidden.word, w().absent.word)),
  ...pageRowsOf('the home page /?tag=<tag>', everyone, ({ page }) => pagePair(page, (v) => `/?tag=${v}`, w().hidden.tag, w().absent.tag)),
  ...pageRowsOf('the deck page /decks/<id>', everyone, ({ page }) => pagePair(page, (v) => `/decks/${v}`, w().hidden.id, w().absent.id)),
  // The API.
  ...rowsOf('GET /api/decks', everyone, (c) => apiAlone(c, '/api/decks')),
  ...rowsOf('GET /api/decks?q=<word>', everyone, (c) => apiPair(c, (v) => `/api/decks?q=${v}`, w().hidden.word, w().absent.word)),
  ...rowsOf('GET /api/decks?tag=<tag>', everyone, (c) => apiPair(c, (v) => `/api/decks?tag=${v}`, w().hidden.tag, w().absent.tag)),
  ...rowsOf('GET /api/decks/<id>', everyone, (c) => apiPair(c, (v) => `/api/decks/${v}`, w().hidden.id, w().absent.id)),
  // The CLI's search.
  ...rowsOf('the CLI search <word>', tokenHolders, async (c) => cliPair(c, (v) => ['search', v], w().hidden.word, w().absent.word)),
  ...rowsOf('the CLI search --tag <tag>', tokenHolders, async (c) => cliPair(c, (v) => ['search', '--tag', v], w().hidden.tag, w().absent.tag)),
  // The decks origin: the caller's credentials alone (no cookie, or only
  // the app's session cookie), then with A's decks cookie, then with a
  // forged or an expired grant of the hidden deck.
  ...rowsOf("the decks origin with the caller's credentials only", everyone, (c) => decksRefuse(c, ['/', '/index.html', ...hiddenFiles()])),
  ...rowsOf("the decks origin with A's decks cookie from A's own deck", everyone, async (c) => {
    // The cookie is live: it opens A's deck.
    const own = await decksGet('/', { ...headersOf(c), cookie: [headersOf(c).cookie, w().aDecksCookie].filter(Boolean).join('; ') })
    assert.equal(own.status, 200, "A's decks cookie opens A's own deck")
    noLeak("A's own deck on the decks origin", own.body)
    await decksRefuse(c, hiddenFiles(), { cookie: w().aDecksCookie })
  }),
  ...rowsOf('the decks origin with a forged spot_grant', everyone, async (c) => {
    const paths = [`/?spot_grant=${w().forged}`, `${hiddenFiles()[0]}?spot_grant=${w().forged}`]
    await decksRefuse(c, paths)
    await decksRefuse(c, paths, { cookie: w().aDecksCookie })
  }),
  ...rowsOf('the decks origin with an expired spot_grant', everyone, async (c) => {
    await untilExpired()
    const paths = [`/?spot_grant=${w().expired}`, `${hiddenFiles()[0]}?spot_grant=${w().expired}`]
    await decksRefuse(c, paths)
    await decksRefuse(c, paths, { cookie: w().aDecksCookie })
  }),
]

// A failure names the way in and the caller.
async function named(row: Row, check: () => Promise<void>) {
  try {
    await check()
  } catch (err) {
    if (err instanceof Error) {
      const was = err.message
      err.message = `${row.wayIn}, as ${row.caller}: ${was}`
      // The reporters print the stack, made with the old message.
      if (err.stack !== undefined) err.stack = err.stack.replace(was, err.message)
    }
    throw err
  }
}

// The control: B, the owner, finds the deck every way, so the rows below
// would see a leak.
test('the owner B finds the hidden deck by its word and tag, opens it and its files', async () => {
  const { b, hidden } = w()
  const ids = async (path: string) => (await api<{ decks: Deck[] }>(path, { token: b.token })).body.decks.map((d) => d.id)
  assert.ok((await ids('/api/decks')).includes(hidden.id))
  assert.ok((await ids(`/api/decks?q=${hidden.word}`)).includes(hidden.id))
  assert.ok((await ids(`/api/decks?tag=${hidden.tag}`)).includes(hidden.id))
  const found = cli(b.token, ['search', hidden.word])
  assert.equal(found.status, 0, found.stderr)
  assert.match(found.stdout, new RegExp(hidden.title))
  const tagged = cli(b.token, ['search', '--tag', hidden.tag])
  assert.match(tagged.stdout, new RegExp(hidden.title))

  const opened = await api<Deck>(`/api/decks/${hidden.id}`, { token: b.token })
  const frame = await fetch(opened.body.frameUrl ?? '')
  assert.equal(frame.status, 200)
  assert.match(await frame.text(), new RegExp(hidden.word))
  const cookie = frame.headers.getSetCookie().map((c) => c.split(';')[0] ?? '').find((c) => c.startsWith('slidev_spot_decks=')) ?? ''
  for (const path of hiddenFiles()) {
    const file = await decksGet(path, { cookie })
    assert.equal(file.status, 200, `B's decks cookie serves ${path}`)
    assert.match(file.body, new RegExp(hidden.word))
  }
})

browserTest('the owner B sees the hidden deck on the home page, by its word and tag, and on its page', async (page, context) => {
  const { b, hidden } = w()
  const [name, value] = b.cookie.split('=') as [string, string]
  await context.addCookies([{ name, value, url: p.appUrl, httpOnly: true, sameSite: 'Lax' }])
  for (const path of ['/', `/?q=${hidden.word}`, `/?tag=${hidden.tag}`]) {
    const got = await pageText(page, path)
    assert.match(got.text, new RegExp(hidden.title), path)
  }
  const deck = await pageText(page, `/decks/${hidden.id}`)
  assert.match(deck.text, new RegExp(hidden.title))
})

for (const row of rows) {
  const name = `${row.wayIn}, as ${row.caller}`
  if (row.page) {
    browserTest(name, async (page, context) => {
      await asBrowser(context, row.caller)
      await named(row, () => row.check({ page, context }))
    })
  } else {
    test(name, () => named(row, () => row.check(row.caller)))
  }
}
