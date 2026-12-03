// The views of a deck and its owner's statistics, with the real Slidev
// build of the sales-pitch deck (four slides). The owner publishes it, makes
// it visible to everyone signed in and creates a share link. Viewer A opens
// /decks/<id> and turns to slide 2 inside the frame, viewer B opens
// /decks/<id>/3 and turns to slide 4, and someone signed out opens the share
// link and stays on slide 1.
//
// A view's furthest page is the page it started at: a built Slidev SPA
// tells its parent nothing about the slides turned to inside the frame
// (its embedded control runs only on Slidev's dev server), and slidev-spot
// does not change the SPA, so the three views reach pages 1, 3 and 1.
//
// Checked: the owner's stats count the three views with that drop-off, and
// the panel on the owner's deck page shows the same numbers, with and
// without the owner's own view (SC-001); the share-link view is stored
// without a user (SC-001); a signed-in user who may see the deck gets the
// stats API's missing-deck 404 and no panel on the deck page (SC-002); the
// stored slides.md and dist files are byte for byte what they were before
// anyone opened the deck (SC-003).
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { before, test } from 'node:test'
import type { BrowserContext, Frame, Page } from 'playwright-core'

import { browser, browserTest } from '../harness/browser.ts'
import {
  api,
  eventually,
  newMember,
  p,
  publish,
  readData,
  salesPitch,
  signInBrowser,
  unique,
  type Member,
} from '../harness/product.ts'

interface Stats {
  total: number
  days: { date: string; opens: number }[]
  pages: { page: number; views: number }[]
}

// The headings of the sales-pitch deck's slides 1 to 4.
const slideHeadings = ['Lumen Analytics', '課題 · Problem', '導入効果', 'ありがとうございました']

// Where each view starts (its route page) and the slide it turns to.
const viewerA = { start: 1, turnTo: 2 }
const viewerB = { start: 3, turnTo: 4 }

interface World {
  owner: Member
  a: Member
  b: Member
  id: string
  linkUrl: string
  // sha256 of every stored file of the deck, by its path under the deck's
  // directory in DATA_DIR, before anyone opened the deck.
  stored: Map<string, string>
  // The owner's stats right after the three views, before the owner opened
  // the deck page.
  stats: Stats
  // How many statistics panels (or their 'Views' headings) viewer A's deck
  // page showed.
  panelsForA: number
}

let world: World | undefined
const w = (): World => {
  assert.ok(world, 'the deck was published and opened three times')
  return world
}

// The SHA-256 of every file under the deck's directory in DATA_DIR
// (decks/<id>/<content>/slides.md and dist/...).
function storedFiles(id: string): Map<string, string> {
  return readData((dir) => {
    const root = join(dir, 'decks', id)
    const out = new Map<string, string>()
    for (const entry of readdirSync(root, { recursive: true, withFileTypes: true })) {
      if (!entry.isFile()) continue
      const path = join(entry.parentPath, entry.name)
      out.set(relative(root, path), createHash('sha256').update(readFileSync(path)).digest('hex'))
    }
    return out
  })
}

// The stored views of the deck: user_id (null signed out or by a link) and
// furthest_page, oldest first.
function storedViews(id: string): { user: number | null; page: number }[] {
  return readData((dir) => {
    const db = new DatabaseSync(join(dir, 'slidev-spot.db'), { readOnly: true })
    try {
      return db
        .prepare('SELECT user_id, furthest_page FROM deck_views WHERE deck_id = ? ORDER BY id')
        .all(id)
        .map((r) => ({ user: r.user_id === null ? null : Number(r.user_id), page: Number(r.furthest_page) }))
    } finally {
      db.close()
    }
  })
}

async function stats(id: string, auth: { token: string }, query = ''): Promise<Stats> {
  const res = await api<Stats>(`/api/decks/${id}/stats${query}`, auth)
  assert.equal(res.status, 200, `GET /api/decks/${id}/stats${query}: ${JSON.stringify(res.body)}`)
  return res.body
}

// What views reaching furthest pages show as the drop-off of a deck of
// pages pages: for each page, the views whose furthest page is it or later.
function dropOff(furthest: number[], pages: number): { page: number; views: number }[] {
  return Array.from({ length: pages }, (_, i) => ({ page: i + 1, views: furthest.filter((f) => f >= i + 1).length }))
}

// The deck's frame on the decks origin.
function deckFrame(page: Page): Frame {
  const frame = page.frames().find((f) => f !== page.mainFrame() && new URL(f.url()).origin === new URL(p.decksUrl).origin)
  assert.ok(frame, 'the page has the deck frame')
  return frame
}

// Opens path in page and waits until the deck's frame shows the slide of
// the route page and the page's POST /api/views was answered; answers that
// status.
async function openDeck(page: Page, path: string, start: number): Promise<number> {
  const recorded = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/views' && r.request().method() === 'POST')
  // Handled now, so a failure before it is awaited is not an unhandled
  // rejection that a later test would be blamed for.
  recorded.catch(() => {})
  await page.goto(`${p.appUrl}${path}`)
  await page
    .frameLocator('iframe.frame')
    .getByRole('heading', { name: slideHeadings[start - 1] ?? '' })
    .waitFor({ state: 'visible' })
  return (await recorded).status()
}

// Presses ArrowRight inside the frame until it shows slide `to`.
async function turnTo(page: Page, from: number, to: number): Promise<void> {
  const body = page.frameLocator('iframe.frame').locator('body')
  for (let n = from + 1; n <= to; n++) {
    await body.press('ArrowRight')
    await eventually(`the frame at slide ${n}`, async () => (new URL(deckFrame(page).url()).hash === `#/${n}` ? true : undefined))
    await page
      .frameLocator('iframe.frame')
      .getByRole('heading', { name: slideHeadings[n - 1] ?? '' })
      .waitFor({ state: 'visible' })
  }
}

async function inNewContext<T>(fn: (page: Page, context: BrowserContext) => Promise<T>): Promise<T> {
  const context = await (await browser()).newContext({ locale: 'en-US' })
  try {
    return await fn(await context.newPage(), context)
  } finally {
    await context.close()
  }
}

before(async () => {
  const owner = await newMember('owner')
  const a = await newMember('viewer-a')
  const b = await newMember('viewer-b')
  const published = await publish({ token: owner.token }, unique('sales-pitch'), salesPitch())
  assert.equal(published.status, 201, 'the owner publishes the sales-pitch deck')
  const id = published.body.id
  const visible = await api(`/api/decks/${id}/visibility`, { token: owner.token }, { method: 'PUT', json: { level: 'signed_in', groups: [] } })
  assert.equal(visible.status, 200, `PUT visibility signed_in: ${JSON.stringify(visible.body)}`)
  const link = await api<{ url: string }>(`/api/decks/${id}/links`, { token: owner.token }, { method: 'POST', json: { expiresIn: 3600 } })
  assert.equal(link.status, 201, `POST links: ${JSON.stringify(link.body)}`)
  const stored = storedFiles(id)
  assert.ok(stored.size > 2, `the deck's files are stored under decks/${id}: ${[...stored.keys()].join(', ')}`)

  const panelsForA = await inNewContext(async (page, context) => {
    await signInBrowser(context, a.username, a.password)
    assert.equal(await openDeck(page, `/decks/${id}`, viewerA.start), 201, "viewer A's opening is recorded")
    await turnTo(page, viewerA.start, viewerA.turnTo)
    // The whole page is there: its version history comes after the frame.
    await page.getByRole('heading', { name: 'Versions' }).waitFor()
    return (await page.locator('.deck-stats').count()) + (await page.getByRole('heading', { name: 'Views', exact: true }).count())
  })
  await inNewContext(async (page, context) => {
    await signInBrowser(context, b.username, b.password)
    assert.equal(await openDeck(page, `/decks/${id}/${viewerB.start}`, viewerB.start), 201, "viewer B's opening is recorded")
    await turnTo(page, viewerB.start, viewerB.turnTo)
  })
  await inNewContext(async (page) => {
    assert.equal(await openDeck(page, new URL(link.body.url).pathname, 1), 201, 'the share-link opening is recorded')
  })

  world = { owner, a, b, id, linkUrl: link.body.url, stored, stats: await stats(id, { token: owner.token }), panelsForA }
})

test("the owner's stats count the three views, each up to the page it started at (SC-001)", () => {
  const { stats } = w()
  assert.equal(stats.total, 3)
  assert.deepEqual(stats.pages, dropOff([viewerA.start, viewerB.start, 1], slideHeadings.length))
  assert.equal(stats.days.length, 30)
  assert.equal(stats.days.at(-1)?.opens, 3, 'the three opens are on the last day, today')
  assert.equal(
    stats.days.slice(0, -1).reduce((n, d) => n + d.opens, 0),
    0,
    'no other day has opens',
  )
})

test('the share-link view is stored without a user, the signed-in ones with theirs (SC-001)', () => {
  const { a, b, owner, id } = w()
  const views = storedViews(id).filter((v) => v.user !== owner.id)
  assert.deepEqual(views, [
    { user: a.id, page: viewerA.start },
    { user: b.id, page: viewerB.start },
    { user: null, page: 1 },
  ])
})

browserTest("the owner's deck page shows the views, and leaves out the owner's own on request (SC-001)", async (page, context) => {
  const { owner, id } = w()
  await signInBrowser(context, owner.username, owner.password)
  assert.equal(await openDeck(page, `/decks/${id}`, 1), 201, "the owner's own opening is recorded too")
  const panel = page.locator('section.deck-stats')
  const total = panel.locator('.total-number')
  const version = panel.getByLabel('Version')
  const showing = (n: number) =>
    eventually(`the panel's total ${n}`, async () => ((await total.textContent()) === String(n) ? true : undefined))
  // The panel's first answer may have come before the owner's view was
  // stored; each choice asks again, and the deck has only version 1.
  await total.waitFor()
  await version.selectOption('1')
  await showing(4)
  await version.selectOption('')
  await showing(4)
  const own = await stats(id, { token: owner.token })
  assert.equal(own.total, 4, "the stats API counts the owner's view as well")
  assert.deepEqual(own.pages, dropOff([viewerA.start, viewerB.start, 1, 1], slideHeadings.length))

  const without = await stats(id, { token: owner.token }, '?excludeOwn=1')
  assert.equal(without.total, 3, "excludeOwn leaves out the owner's own view")
  assert.deepEqual(without.pages, dropOff([viewerA.start, viewerB.start, 1], slideHeadings.length))

  await panel.getByLabel('Exclude my own views').check()
  await showing(3)
  // The drop-off chart's table: each page with the views that reached it.
  const rows = panel.locator('.chart.pages table tbody tr')
  await eventually('the drop-off without the own view', async () => {
    const got = await rows.evaluateAll((trs) => trs.map((tr) => [tr.querySelector('th')?.textContent, tr.querySelector('td')?.textContent]))
    const want = without.pages.map((pg) => [String(pg.page), String(pg.views)])
    return JSON.stringify(got) === JSON.stringify(want) ? true : undefined
  })
  const todayOpens = panel.locator('.chart.days table tbody tr').last().locator('td')
  assert.equal(await todayOpens.textContent(), '3', "today's opens without the owner's own view")
})

test('a signed-in user who may see the deck gets the 404 of a missing deck for its stats, and no panel (SC-002)', async () => {
  const { a, id, panelsForA } = w()
  const deck = await api(`/api/decks/${id}`, { token: a.token })
  assert.equal(deck.status, 200, 'viewer A may see the deck')
  const missing = '0123456789abcdef'
  for (const query of ['', '?excludeOwn=1', '?version=1']) {
    const theirs = await api(`/api/decks/${id}/stats${query}`, { token: a.token })
    const none = await api(`/api/decks/${missing}/stats${query}`, { token: a.token })
    assert.equal(theirs.status, 404, `GET stats${query} as viewer A`)
    assert.deepEqual(theirs.body, none.body, `GET stats${query} as viewer A answers as for a missing deck`)
    const byCookie = await api(`/api/decks/${id}/stats${query}`, { cookie: a.cookie })
    assert.equal(byCookie.status, 404, `GET stats${query} with viewer A's cookie`)
    assert.deepEqual(byCookie.body, none.body)
  }
  const signedOut = await api(`/api/decks/${id}/stats`)
  assert.equal(signedOut.status, 401, 'signed out, the stats API asks to sign in')
  assert.equal(panelsForA, 0, "viewer A's deck page showed no statistics panel")
})

test('opening the deck changes none of its stored files (SC-003)', () => {
  const { id, stored } = w()
  assert.deepEqual(storedFiles(id), stored)
  // And they are the files that were published.
  const source = salesPitch()
  const content = [...stored.keys()].find((k) => k.endsWith('/slides.md'))
  assert.ok(content, 'the stored files have slides.md')
  assert.equal(
    stored.get(content),
    createHash('sha256').update(readFileSync(source.slides)).digest('hex'),
    'the stored slides.md is the published one',
  )
  const dir = content.slice(0, -'slides.md'.length)
  for (const entry of readdirSync(source.dist, { recursive: true, withFileTypes: true })) {
    if (!entry.isFile()) continue
    const path = join(entry.parentPath, entry.name)
    assert.equal(
      stored.get(`${dir}dist/${relative(source.dist, path)}`),
      createHash('sha256').update(readFileSync(path)).digest('hex'),
      `the stored dist/${relative(source.dist, path)} is the published one`,
    )
  }
})
