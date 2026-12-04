/// <reference lib="dom" />
// `make readme-assets`: the README's screenshots, captured from the running
// product. It builds the product (unless E2E_SKIP_BUILD=1), starts the
// test IdP and a fresh product with a new DATA_DIR (harness/launch.ts;
// E2E_TARGET=binary by default, so it runs without docker), seeds sample
// data only, and captures every still of matrix.ts in Chrome: each language
// (en-US, ja-JP) in each colour scheme (light, dark), at one fixed viewport.
// The PNG screenshots are encoded to WebP inside Chrome
// (canvas.toDataURL('image/webp', q)), so nothing new is installed, and
// written to docs/assets/<screen>-<lang>-<theme>.webp. It fails when a page
// shows a password, an API token or the IdP's client secret, or when a
// still is over the size budget. Everything it started is stopped at its
// end, its data removed.
//
// The sample data: users admin, aiko and ben, a local group sales with aiko
// and ben, and the three real Slidev builds committed under
// .formica/playbooks (read, never written), published with the CLI the
// product serves (npx <app>/cli/slidev-spot.tgz publish --prebuilt): aiko's
// sales-pitch (two versions, groups: sales, one share link) and team-theme
// (public), ben's design-review (everyone signed in), with opens of
// sales-pitch by ben, by aiko and through the share link. With the binary,
// the publishes and opens are then moved back over the last three weeks in
// its SQLite database, so the version history and the Views panel look as
// after some use; with the image (E2E_TARGET=image) they all stay on today.
import { randomBytes, createHash } from 'node:crypto'
import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import type { Browser, BrowserContext, Page } from 'playwright-core'

import { launchChrome } from '../../harness/chrome.ts'
import { running, type Running, type Target } from '../../harness/context.ts'
import { startIdp, type Idp } from '../../harness/idp.ts'
import { dockerGateway, image, launch, ledgerFile, must, needDocker, repo, skipBuild, sweep, type Launched } from '../../harness/launch.ts'
import { eventually, helpersFor, slidevDeck, type Deck } from '../../harness/product.ts'
import {
  assetsDir,
  deviceScaleFactor,
  matrix,
  overBudget,
  viewport,
  webpBytes,
  webpQuality,
  type Lang,
  type Screen,
  type Still,
  type Theme,
} from './matrix.ts'

const outDir = join(repo, 'test', 'e2e', 'out', 'readme-assets')
const log = (line: string) => process.stderr.write(`readme-assets: ${line}\n`)

type Helpers = ReturnType<typeof helpersFor>

interface Person {
  username: string
  password: string
  cookie: string
  token: string
}

interface Seed {
  aiko: Person
  ben: Person
  salesPitch: string
  teamTheme: string
  designReview: string
  // The share link of sales-pitch that the seed made.
  link: { id: number; url: string }
  // What no still may show.
  secrets: string[]
}

// What each language searches for on the search still.
const searches: Record<Lang, string> = { en: 'cache', ja: '導入' }

const day = 86_400_000

// When each deck was published, in days before now, oldest version first.
const published = { salesPitch: [21, 4], teamTheme: [9], designReview: [2] }

// The opens of sales-pitch, in the order they are recorded, with the days
// before now each is moved to: those of version 1 first, then, after the
// second publish, those of version 2.
type Opener = 'aiko' | 'ben' | 'link'
const opens: { v1: [Opener, number][]; v2: [Opener, number][] } = {
  v1: [['ben', 20], ['link', 19], ['ben', 19], ['aiko', 17], ['link', 15], ['ben', 14], ['link', 12], ['ben', 10], ['link', 8], ['ben', 6], ['aiko', 5]],
  v2: [['ben', 4], ['link', 3], ['ben', 3], ['aiko', 2], ['link', 1], ['ben', 1], ['link', 0], ['ben', 0], ['link', 0]],
}

async function build(target: Target): Promise<void> {
  if (target === 'image') {
    await needDocker()
    if (skipBuild(process.env)) {
      log(`E2E_SKIP_BUILD=1: using the image ${image} as it is`)
      return
    }
    log(`docker build -t ${image} .`)
    await must('docker build', 'docker', ['build', '-t', image, '.'])
    return
  }
  if (skipBuild(process.env)) {
    log('E2E_SKIP_BUILD=1: using bin/slidev-spot as it is')
    return
  }
  log('make build')
  await must('make build', 'make', ['build'], { stdio: ['ignore', process.stderr, 'inherit'] })
}

function check<T>(what: string, res: { status: number; body: T }, want: number): T {
  if (res.status !== want) throw new Error(`${what} answered ${res.status}: ${JSON.stringify(res.body)}`)
  return res.body
}

async function person(h: Helpers, username: string): Promise<Person> {
  const password = `pw-${randomBytes(12).toString('base64url')}`
  check('POST /api/admin/users', await h.api('/api/admin/users', h.admin(), { method: 'POST', json: { username, password, role: 'user' } }), 201)
  const cookie = await h.signIn(username, password)
  const { token } = await h.newToken(cookie, 'laptop')
  return { username, password, cookie, token }
}

// Publishes one of the committed Slidev builds with the CLI the product
// serves and returns the deck's ID.
async function publishDeck(h: Helpers, who: Person, name: string): Promise<string> {
  const files = slidevDeck(name)
  const run = h.cli(who.token, ['publish', files.dir, '--prebuilt', files.dist])
  if (run.status !== 0) throw new Error(`slidev-spot publish ${name} failed (exit ${run.status}): ${run.stderr}`)
  const list = check('GET /api/decks', await h.api<{ decks: Deck[] }>('/api/decks', { token: who.token }), 200)
  const deck = list.decks.find((d) => d.name === name)
  if (deck === undefined) throw new Error(`the CLI published ${name}, but ${who.username}'s list has no such deck`)
  return deck.id
}

// One open of the deck, as the deck page records it: a view key from the
// deck (or the share link), then POST /api/views from the app's origin.
async function open(site: Running, h: Helpers, seedPart: { aiko: Person; ben: Person; linkToken: string }, deckId: string, who: Opener) {
  const got =
    who === 'link'
      ? await h.api<{ viewKey: string }>(`/api/shared/${encodeURIComponent(seedPart.linkToken)}`)
      : await h.api<{ viewKey: string }>(`/api/decks/${encodeURIComponent(deckId)}`, { cookie: seedPart[who].cookie })
  const { viewKey } = check(`opening ${deckId} as ${who}`, got, 200)
  const res = await fetch(`${site.appUrl}/api/views`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: site.appUrl },
    body: JSON.stringify({ key: viewKey }),
  })
  await res.body?.cancel()
  if (res.status !== 204) throw new Error(`POST /api/views answered ${res.status}`)
}

async function seed(site: Running, h: Helpers, idp: Idp): Promise<Seed> {
  const admin = h.admin()
  const aiko = await person(h, 'aiko')
  const ben = await person(h, 'ben')
  const group = check('POST /api/admin/groups', await h.api<{ id: number }>('/api/admin/groups', admin, { method: 'POST', json: { name: 'sales' } }), 201)
  for (const who of ['aiko', 'ben']) {
    const users = check('GET /api/admin/users', await h.api<{ users: { id: number; username: string }[] }>('/api/admin/users', admin), 200)
    const id = users.users.find((u) => u.username === who)?.id
    check(`adding ${who} to sales`, await h.api(`/api/admin/groups/${group.id}/members/${id}`, admin, { method: 'PUT' }), 204)
  }
  log('publishing the decks with the served CLI')
  const salesPitch = await publishDeck(h, aiko, 'sales-pitch')
  const teamTheme = await publishDeck(h, aiko, 'team-theme')
  const designReview = await publishDeck(h, ben, 'design-review')
  const visibility = async (who: Person, id: string, level: string, groups: number[] = []) =>
    check(`PUT visibility of ${id}`, await h.api(`/api/decks/${id}/visibility`, { cookie: who.cookie }, { method: 'PUT', json: { level, groups } }), 200)
  await visibility(aiko, salesPitch, 'groups', [group.id])
  await visibility(aiko, teamTheme, 'public')
  await visibility(ben, designReview, 'signed_in')
  const link = check(
    'POST /api/decks/{id}/links',
    await h.api<{ id: number; url: string }>(`/api/decks/${salesPitch}/links`, { cookie: aiko.cookie }, { method: 'POST', json: { expiresIn: 30 * day / 1000, version: 'latest' } }),
    201,
  )
  const linkToken = new URL(link.url).pathname.split('/').pop() ?? ''
  log('recording opens')
  for (const [who] of opens.v1) await open(site, h, { aiko, ben, linkToken }, salesPitch, who)
  if ((await publishDeck(h, aiko, 'sales-pitch')) !== salesPitch) throw new Error('the second publish of sales-pitch made another deck')
  for (const [who] of opens.v2) await open(site, h, { aiko, ben, linkToken }, salesPitch, who)
  return {
    aiko,
    ben,
    salesPitch,
    teamTheme,
    designReview,
    link: { id: link.id, url: link.url },
    secrets: [site.admin.password, aiko.password, ben.password, aiko.token, ben.token, admin.token, idp.clientSecret],
  }
}

// Moves the publishes and opens of the seed back in time, in the binary's
// SQLite database (times are Unix milliseconds), while the product runs:
// it reads them from the database on every request.
function backdate(dataDir: string, s: Seed): void {
  const db = new DatabaseSync(join(dataDir, 'slidev-spot.db'))
  try {
    db.exec('PRAGMA busy_timeout = 5000')
    const now = Date.now()
    // Spread over the day, deterministically: the n-th time of a day is
    // a few hours apart from the others, and never in the future.
    const at = (daysAgo: number, n: number) => now - daysAgo * day - (daysAgo === 0 ? (n + 1) * 7 * 60_000 : ((n * 5 + 2) % 12) * 3_600_000)
    const decks: [string, number[]][] = [
      [s.salesPitch, published.salesPitch],
      [s.teamTheme, published.teamTheme],
      [s.designReview, published.designReview],
    ]
    db.exec('BEGIN IMMEDIATE')
    for (const [id, days] of decks) {
      days.forEach((d, i) => db.prepare('UPDATE deck_versions SET published_at = ? WHERE deck_id = ? AND version = ?').run(at(d, 9), id, i + 1))
      db.prepare('UPDATE decks SET created_at = ?, updated_at = ? WHERE id = ?').run(at(days[0] ?? 0, 9), at(days.at(-1) ?? 0, 9), id)
    }
    const ids = db.prepare('SELECT id FROM deck_views WHERE deck_id = ? ORDER BY id').all(s.salesPitch).map((r) => Number(r.id))
    const planned = [...opens.v1, ...opens.v2]
    if (ids.length !== planned.length) throw new Error(`sales-pitch has ${ids.length} opens, not the ${planned.length} recorded`)
    const perDay = new Map<number, number>()
    ids.forEach((id, i) => {
      const daysAgo = planned[i]?.[1] ?? 0
      const n = perDay.get(daysAgo) ?? 0
      perDay.set(daysAgo, n + 1)
      db.prepare('UPDATE deck_views SET viewed_at = ? WHERE id = ?').run(at(daysAgo, n), id)
    })
    db.exec('COMMIT')
  } finally {
    db.close()
  }
}

// Approves an MCP client named Claude for aiko on the consent page, as an
// MCP client's sign-in does, so Settings lists it.
async function approveMcpClient(site: Running, context: BrowserContext): Promise<void> {
  const meta = (await (await fetch(`${site.appUrl}/.well-known/oauth-authorization-server`)).json()) as Record<string, string>
  const redirect = 'http://127.0.0.1:9/callback'
  const reg = await fetch(meta.registration_endpoint ?? '', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ client_name: 'Claude', redirect_uris: [redirect], grant_types: ['authorization_code'], token_endpoint_auth_method: 'none' }),
  })
  const client = (await reg.json()) as { client_id: string }
  const start = new URL(meta.authorization_endpoint ?? '')
  const params = {
    response_type: 'code',
    client_id: client.client_id,
    redirect_uri: redirect,
    code_challenge: createHash('sha256').update(randomBytes(32).toString('base64url')).digest('base64url'),
    code_challenge_method: 'S256',
    state: 'readme',
    scope: 'decks',
  }
  for (const [k, v] of Object.entries(params)) start.searchParams.set(k, v)
  const page = await context.newPage()
  // The consent page sends the browser back to the client, which is not
  // there: the request is answered here.
  await page.route(`${redirect}**`, (route) => route.fulfill({ status: 200, contentType: 'text/plain', body: 'ok' }))
  await page.goto(start.toString())
  await Promise.all([
    page.waitForRequest((r) => r.url().startsWith(redirect), { timeout: 15_000 }),
    page.getByRole('button', { name: 'Allow' }).click(),
  ])
  await page.close()
}

// Waits until the page and its frames have loaded their fonts and images
// and no animation or transition is running.
async function settled(page: Page): Promise<void> {
  await page.waitForLoadState('load')
  for (const frame of page.frames()) {
    await frame.waitForFunction(
      () =>
        document.fonts.status === 'loaded' &&
        [...document.images].every((i) => i.complete) &&
        document.getAnimations().every((a) => a.playState !== 'running'),
      undefined,
      { timeout: 15_000 },
    )
  }
}

// Scrolls el to the top of the viewport, below the page's sticky header.
async function scrollTo(page: Page, selector: string): Promise<void> {
  await page.locator(selector).first().waitFor()
  await page.locator(selector).first().evaluate((el) => {
    const header = document.querySelector('header')
    const offset = header !== null && getComputedStyle(header).position === 'sticky' ? header.getBoundingClientRect().height : 0
    window.scrollTo({ top: el.getBoundingClientRect().top + window.scrollY - offset - 24, behavior: 'instant' })
  })
}

interface Contexts {
  site: Running
  seed: Seed
  lang: Lang
  signedIn: BrowserContext
  signedOut: BrowserContext
}

async function deckPage(c: Contexts): Promise<Page> {
  const page = await c.signedIn.newPage()
  await page.goto(`${c.site.appUrl}/decks/${c.seed.salesPitch}`)
  await page.frameLocator('iframe.frame').getByRole('heading', { level: 1, name: 'Lumen Analytics' }).waitFor({ state: 'visible' })
  return page
}

// Each screen: a page showing it, ready to be captured.
const shots: Record<Screen, (c: Contexts) => Promise<Page>> = {
  'hero-list': async (c) => {
    const page = await c.signedIn.newPage()
    await page.goto(c.site.appUrl)
    await eventually('the three deck cards', async () => ((await page.locator('.results .deck-card').count()) === 3 ? true : undefined))
    return page
  },
  'hero-deck': deckPage,
  signin: async (c) => {
    const page = await c.signedOut.newPage()
    await page.goto(`${c.site.appUrl}/signin`)
    await page.locator('form').first().waitFor()
    return page
  },
  publish: async (c) => {
    const page = await c.signedIn.newPage()
    await page.goto(`${c.site.appUrl}/settings`)
    await scrollTo(page, 'section.publish')
    return page
  },
  view: async (c) => {
    // ben's deck, which aiko may see as everyone signed in may, on its
    // second slide.
    const page = await c.signedIn.newPage()
    await page.goto(`${c.site.appUrl}/decks/${c.seed.designReview}/2`)
    await page.frameLocator('iframe.frame').getByRole('heading', { name: 'Flow' }).waitFor({ state: 'visible' })
    await page.frameLocator('iframe.frame').locator('svg[id^="mermaid"], .mermaid svg').first().waitFor({ state: 'visible' })
    return page
  },
  search: async (c) => {
    const page = await c.signedIn.newPage()
    await page.goto(`${c.site.appUrl}/?q=${encodeURIComponent(searches[c.lang])}`)
    await page.locator('.results:not(.refreshing) .deck-card .snippet').first().waitFor()
    return page
  },
  share: async (c) => {
    const page = await deckPage(c)
    await page.locator('.share-open').click()
    await page.locator('dialog .create-link').click()
    await page.locator('dialog .callout input').first().waitFor()
    return page
  },
  versions: async (c) => {
    const page = await deckPage(c)
    await scrollTo(page, '.versions')
    return page
  },
  stats: async (c) => {
    const page = await deckPage(c)
    await page.locator('section.deck-stats .total-number').waitFor()
    await scrollTo(page, 'section.deck-stats')
    return page
  },
  mcp: async (c) => {
    const page = await c.signedIn.newPage()
    await page.goto(`${c.site.appUrl}/settings`)
    await page.locator('section.mcp').getByText('Claude', { exact: true }).waitFor()
    await scrollTo(page, 'section.mcp')
    return page
  },
}

// The text a still shows: the page's and its frames' text and the values
// of their fields.
async function shownText(page: Page): Promise<string> {
  const parts: string[] = []
  for (const frame of page.frames()) {
    parts.push(
      await frame.evaluate(() =>
        [document.body?.innerText ?? '', ...[...document.querySelectorAll('input, textarea')].map((e) => (e as HTMLInputElement).value)].join('\n'),
      ),
    )
  }
  return parts.join('\n')
}

// The share links made by the share still, revoked so every still shows the
// seed's one link. A share link's URL may show on a still: it opens a deck
// of a throwaway product that is gone at the end of the run.
async function revokeNewLinks(h: Helpers, s: Seed): Promise<void> {
  const list = check('GET links', await h.api<{ links: { id: number }[] }>(`/api/decks/${s.salesPitch}/links`, { cookie: s.aiko.cookie }), 200)
  for (const l of list.links) {
    if (l.id !== s.link.id) check('DELETE link', await h.api(`/api/decks/${s.salesPitch}/links/${l.id}`, { cookie: s.aiko.cookie }, { method: 'DELETE' }), 204)
  }
}

async function toWebp(enc: Page, png: Buffer): Promise<Buffer> {
  const url = await enc.evaluate(
    async ([b64, q]) => {
      const img = new Image()
      img.src = `data:image/png;base64,${b64}`
      await img.decode()
      const canvas = document.createElement('canvas')
      canvas.width = img.naturalWidth
      canvas.height = img.naturalHeight
      canvas.getContext('2d')?.drawImage(img, 0, 0)
      return canvas.toDataURL('image/webp', q)
    },
    [png.toString('base64'), webpQuality] as const,
  )
  return webpBytes(url)
}

async function capture(browser: Browser, site: Running, h: Helpers, s: Seed): Promise<{ file: string; bytes: number }[]> {
  const encoding = await browser.newContext()
  try {
    return await captureWith(browser, await encoding.newPage(), site, h, s)
  } finally {
    await encoding.close()
  }
}

async function captureWith(browser: Browser, enc: Page, site: Running, h: Helpers, s: Seed): Promise<{ file: string; bytes: number }[]> {
  const dir = join(repo, assetsDir)
  mkdirSync(dir, { recursive: true })
  const written: { file: string; bytes: number }[] = []
  const problems: string[] = []
  const groups = new Map<string, Still[]>()
  for (const still of matrix()) groups.set(`${still.lang}/${still.theme}`, [...(groups.get(`${still.lang}/${still.theme}`) ?? []), still])
  for (const stills of groups.values()) {
    const first = stills[0]
    if (first === undefined) continue
    const options = { viewport, deviceScaleFactor, locale: first.locale, colorScheme: first.theme as Theme, timezoneId: 'UTC', reducedMotion: 'no-preference' as const }
    const signedIn = await browser.newContext(options)
    const signedOut = await browser.newContext(options)
    // Opening a deck for a still is not an open to count.
    for (const ctx of [signedIn, signedOut]) await ctx.route('**/api/views', (route) => route.fulfill({ status: 204 }))
    await h.signInBrowser(signedIn, s.aiko.username, s.aiko.password)
    try {
      for (const still of stills) {
        const page = await shots[still.screen]({ site, seed: s, lang: still.lang, signedIn, signedOut })
        await settled(page)
        const shown = (await shownText(page)).toLowerCase()
        const leaked = s.secrets.filter((x) => shown.includes(x.toLowerCase()))
        if (leaked.length > 0) throw new Error(`${still.file} would show ${leaked.length} secret(s) (a password, token or client secret)`)
        const png = await page.screenshot({ type: 'png' })
        await page.close()
        if (still.screen === 'share') await revokeNewLinks(h, s)
        const webp = await toWebp(enc, png)
        const over = overBudget([{ file: still.file, bytes: webp.length }])
        if (over.length > 0) {
          problems.push(...over)
          continue
        }
        writeFileSync(join(dir, still.file), webp)
        written.push({ file: still.file, bytes: webp.length })
        log(`${still.file} ${(webp.length / 1000).toFixed(1)} KB`)
      }
    } finally {
      await signedIn.close()
      await signedOut.close()
    }
  }
  if (problems.length > 0) throw new Error(`stills over the budget (not written):\n${problems.join('\n')}`)
  return written
}

async function main(): Promise<void> {
  const target = (process.env.E2E_TARGET || 'binary') as Target
  if (target !== 'binary' && target !== 'image') throw new Error(`E2E_TARGET must be binary or image, not ${target}`)
  rmSync(outDir, { recursive: true, force: true })
  mkdirSync(outDir, { recursive: true })
  const ledger = join(outDir, ledgerFile)
  const cleanups: (() => Promise<void>)[] = [() => sweep(ledger)]
  let browser: Browser | undefined
  try {
    await build(target)
    const idp = target === 'image' ? await startIdp({ listen: '0.0.0.0', host: await dockerGateway() }) : await startIdp({ listen: '127.0.0.1', host: '127.0.0.1' })
    cleanups.push(() => idp.close())
    const launched: Launched = await launch({
      target,
      admin: { username: 'admin', password: `pw-${randomBytes(12).toString('base64url')}` },
      // SQLite and the volume, whatever the caller's environment says: the
      // seed is moved back in time in the SQLite database.
      env: { OIDC_ISSUER: idp.issuer, OIDC_CLIENT_ID: idp.clientId, OIDC_CLIENT_SECRET: idp.clientSecret, DATABASE_URL: '', S3_ENDPOINT: '', S3_BUCKET: '', S3_ACCESS_KEY_ID: '', S3_SECRET_ACCESS_KEY: '', S3_REGION: '' },
      logFile: join(outDir, 'product.log'),
      ledger,
    })
    cleanups.push(() => launched.stop(), () => launched.logs())
    const site = running(launched.site)
    log(`product at ${site.appUrl} (${target})`)
    const h = helpersFor(site)
    const s = await seed(site, h, idp)
    if (site.dataDir !== undefined) backdate(site.dataDir, s)
    else log('E2E_TARGET=image: the publishes and opens stay on today')
    browser = await launchChrome()
    const approving = await browser.newContext()
    await h.signInBrowser(approving, s.aiko.username, s.aiko.password)
    await approveMcpClient(site, approving)
    await approving.close()
    const written = await capture(browser, site, h, s)
    const total = written.reduce((n, w) => n + w.bytes, 0)
    log(`${written.length} stills in ${assetsDir}, ${(total / 1e6).toFixed(2)} MB, the largest ${(Math.max(...written.map((w) => w.bytes)) / 1000).toFixed(1)} KB`)
  } finally {
    await browser?.close()
    for (const fn of cleanups.reverse()) await fn().catch((err: Error) => log(`cleanup: ${err.message}`))
  }
}

main().catch((err: Error) => {
  log(err.stack ?? err.message)
  process.exitCode = 1
})
