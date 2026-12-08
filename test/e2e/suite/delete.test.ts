<<<<<<< HEAD
// Deleting a deck from its page in Chrome, with the real Slidev build of the
// sales-pitch deck. A member publishes it, makes it visible to everyone
// signed in and creates a share link; a second member can see it.
//
// Checked: the second member's deck page has no delete control; the owner
// presses Delete deck, the dialog names the deck, one confirm sends one
// DELETE and the page goes to the deck list, which no longer has the deck,
// and the API answers 404 for it; a frame the owner opened before in another
// tab gets, on its next navigation, the same 404 with the same body as the
// frame of a revoked share link; the deleted deck's share link page says
// what an unknown link's page says; the admin's usage counts the delete once,
// from the screen; no page logs a console error or throws, apart from the
// 404s the test asks for on purpose (filtered by their exact URLs). The deck
// page with the control and the open dialog are saved for SC-004 in English
// and Japanese, light and dark, as
// <out>/screenshots/delete-<lang>-<theme>-{control,confirm}.png.
//
// The UI strings are the ones of ui/src/i18n: deck.delete.open,
// deck.delete.title, deck.delete.confirm, deck.delete.cancel and
// shared.notFound.
import assert from 'node:assert/strict'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { after, before, test } from 'node:test'
import type { BrowserContext, Frame, Page, Response } from 'playwright-core'

import { browser, browserTest } from '../harness/browser.ts'
import { product } from '../harness/context.ts'
import {
  admin,
  api,
  eventually,
  newMember,
  p,
  publish,
  salesPitch,
  signInBrowser,
  unique,
  type Deck,
  type Member,
} from '../harness/product.ts'

const strings = {
  en: {
    open: 'Delete deck',
    title: (t: string) => `Delete “${t}”?`,
    confirm: 'Delete for good',
    cancel: 'Cancel',
    notFound: 'This link has expired, was revoked, or doesn’t exist',
  },
  ja: {
    open: '資料を削除',
    title: (t: string) => `「${t}」を削除しますか？`,
    confirm: '完全に削除する',
    cancel: 'やめる',
    notFound: 'このリンクは期限切れか、取り消されたか、存在しません',
  },
}

// The sales-pitch deck's first slide.
const firstSlide = 'Lumen Analytics'

interface Counts {
  screen: number
  cli: number
  mcp: number
}

interface World {
  owner: Member
  viewer: Member
  // The deck that is deleted, and the path of its share link (/s/<token>).
  doomed: Deck
  doomedLink: string
  // Another deck of the owner that stays: its card shows that the deck list
  // loaded, and its page is the one of the screenshots.
  kept: Deck
  // The admin's delete counts of this week before anything was deleted.
  before: Counts
}

let world: World | undefined
const w = (): World => {
  assert.ok(world, 'the decks were published')
  return world
}

// This week's delete counts, as the admin's usage report has them.
async function deleteCounts(): Promise<Counts> {
  const res = await api<{ weeks: { counts: Record<string, Partial<Counts> | undefined> }[] }>('/api/admin/kpis?weeks=1', admin())
  assert.equal(res.status, 200, `GET /api/admin/kpis?weeks=1: ${JSON.stringify(res.body)}`)
  const week = res.body.weeks.at(-1)
  assert.ok(week, 'the report has this week')
  const d = week.counts.delete ?? {}
  return { screen: d.screen ?? 0, cli: d.cli ?? 0, mcp: d.mcp ?? 0 }
}

async function shareLink(deck: Deck, owner: Member): Promise<{ id: number; path: string }> {
  const res = await api<{ id: number; url: string }>(`/api/decks/${deck.id}/links`, { token: owner.token }, { method: 'POST', json: { expiresIn: 3600 } })
  assert.equal(res.status, 201, `POST /api/decks/${deck.id}/links: ${JSON.stringify(res.body)}`)
  return { id: res.body.id, path: new URL(res.body.url).pathname }
}

// Every console error and uncaught exception of a page, with the URL Chrome
// gives for it (for a failed load, the resource's URL), and the URLs the
// deck's frame (any frame but the app's own) and the app's page asked for.
type Logged = { text: string; url: string }
interface Watched {
  logged: Logged[]
  fromFrames: Set<string>
  fromApp: Set<string>
}

// The app's own page logs an error when it asks for a screen wake lock, so
// that only the deck's frame may (see deckOwn).
const appWakeLock = `if (window === window.top && navigator.wakeLock) {
  const request = navigator.wakeLock.request.bind(navigator.wakeLock)
  navigator.wakeLock.request = (...args) => {
    console.error('the app asked for a screen wake lock')
    return request(...args)
  }
}`

// Starts watching page; call it before the page's first navigation.
async function watch(page: Page): Promise<Watched> {
  const watched: Watched = { logged: [], fromFrames: new Set(), fromApp: new Set() }
  await page.addInitScript(appWakeLock)
  page.on('request', (r) => {
    ;(r.frame() === page.mainFrame() ? watched.fromApp : watched.fromFrames).add(r.url())
  })
  page.on('console', (m) => {
    if (m.type() === 'error') watched.logged.push({ text: m.text(), url: m.location().url })
  })
  page.on('pageerror', (err) => watched.logged.push({ text: `pageerror: ${err.name}: ${err.message}`, url: '' }))
  return watched
}

// What the sales-pitch deck's own SPA logs inside its frame, whatever
// slidev-spot does: its cover asks source.unsplash.com for a background
// (the sandbox has no internet), and Slidev asks for a screen wake lock,
// which headless Chrome refuses. Chrome does not say which frame threw, so
// the refusal is let through on any page, and the app's own page logs its
// own error if it ever asks for a wake lock (appWakeLock). A failed load
// outside the product's two origins is the deck's only when its frame, and
// not the app's page, asked for that URL.
function deckOwn(l: Logged, w: Watched): boolean {
  if (l.text === 'pageerror: NotAllowedError: Wake Lock permission request denied') return true
  if (l.url === '' || !w.fromFrames.has(l.url) || w.fromApp.has(l.url)) return false
  const origin = new URL(l.url).origin
  return origin !== new URL(p.appUrl).origin && origin !== new URL(p.decksUrl).origin
}

// Checks that the page logged no error, apart from the deck's own and the
// failed loads of the URLs a test made fail on purpose: such a line is let
// through only when it is Chrome's 404 for exactly one of those URLs.
function assertNoErrors(w: Watched, expected: string[] = []): void {
  const unexpected = w.logged.filter((l) => !deckOwn(l, w) && !(expected.includes(l.url) && /status of 404/.test(l.text)))
  assert.deepEqual(unexpected, [], 'no console errors or uncaught exceptions')
}

async function inContext<T>(
  options: { locale?: string; colorScheme?: 'light' | 'dark' },
  fn: (context: BrowserContext) => Promise<T>,
): Promise<T> {
  const context = await (await browser()).newContext({ locale: 'en-US', ...options })
  try {
    return await fn(context)
  } finally {
    await context.close()
  }
}

// The deck's frame on the decks origin.
function deckFrame(page: Page): Frame {
  const frame = page.frames().find((f) => f !== page.mainFrame() && new URL(f.url()).origin === new URL(p.decksUrl).origin)
  assert.ok(frame, 'the page has the deck frame')
  return frame
}

// Opens path and waits until the deck's first slide shows in the frame.
async function openDeck(page: Page, path: string): Promise<void> {
  await page.goto(`${p.appUrl}${path}`)
  await page.frameLocator('iframe').getByRole('heading', { name: firstSlide }).waitFor({ state: 'visible' })
}

// A navigation inside the frame: the deck's own page again, with the grant
// the frame was given (the frame's URL without its slide hash), as a
// reload of the deck does. Answers the status and the body.
async function navigateFrame(frame: Frame, target: string): Promise<{ status: number; body: string }> {
  const res: Response | null = await frame.goto(target)
  assert.ok(res, `the frame navigated to ${target}`)
  return { status: res.status(), body: await res.text() }
}

// Waits until the frame shows the first slide again and has loaded what the
// deck loads lazily (Slidev fetches its drawing controls after the first
// render): a load that a revoke or a delete refuses would be logged as an
// error that no step of the test asked for.
async function settled(frame: Frame): Promise<void> {
  await frame.getByRole('heading', { name: firstSlide }).waitFor({ state: 'visible' })
  await frame.waitForLoadState('networkidle')
}

function reloadTarget(frame: Frame): string {
  const u = new URL(frame.url())
  u.hash = ''
  return u.href
}

// The deck to delete and its owner's token, as soon as it is published.
let published: { id: string; token: string } | undefined

before(async () => {
  const owner = await newMember('owner')
  const viewer = await newMember('viewer')
  const doomed = await publish({ token: owner.token }, unique('doomed'), salesPitch())
  assert.equal(doomed.status, 201, 'the owner publishes the deck to delete')
  published = { id: doomed.body.id, token: owner.token }
  const kept = await publish({ token: owner.token }, unique('kept'), salesPitch())
  assert.equal(kept.status, 201, 'the owner publishes the deck that stays')
  const visible = await api(`/api/decks/${doomed.body.id}/visibility`, { token: owner.token }, { method: 'PUT', json: { level: 'signed_in', groups: [] } })
  assert.equal(visible.status, 200, `PUT visibility signed_in: ${JSON.stringify(visible.body)}`)
  const link = await shareLink(doomed.body, owner)
  world = { owner, viewer, doomed: doomed.body, doomedLink: link.path, kept: kept.body, before: await deleteCounts() }
})

// A failed delete leaves a deck everyone signed in sees; the suites after
// this one would find it in their searches.
after(async () => {
  if (published !== undefined) await api(`/api/decks/${published.id}`, { token: published.token }, { method: 'DELETE' })
})

// The app's own page still fails the check: a load it makes outside the
// product's origins is not exempt, and a wake lock it asks for logs its own
// error (appWakeLock); only Chrome's refusal line is exempt on any page.
browserTest("the error check still catches the app page's own errors", async (page) => {
  const watched = await watch(page)
  await page.goto(`${p.appUrl}/signin`)
  await page.evaluate(async () => {
    await fetch('https://source.unsplash.com/collection/94734566/1920x1080', { mode: 'no-cors' }).catch(() => {})
    await navigator.wakeLock?.request('screen').catch(() => {})
  })
  await eventually('the two errors of the app page', async () => (watched.logged.length >= 2 ? true : undefined))
  assert.throws(() => assertNoErrors(watched), /no console errors/)
  const kept = watched.logged.filter((l) => !deckOwn(l, watched)).map((l) => l.text)
  assert.ok(kept.includes('the app asked for a screen wake lock'), `the app's wake lock is not exempt: ${JSON.stringify(watched.logged)}`)
  assert.ok(kept.some((t) => t.startsWith('Failed to load resource')), `the app's external load is not exempt: ${JSON.stringify(watched.logged)}`)
})

browserTest('a member who may see the deck but does not own it has no delete control', async (page, context) => {
  const { viewer, doomed } = w()
  const logged = await watch(page)
  await signInBrowser(context, viewer.username, viewer.password)
  await openDeck(page, `/decks/${doomed.id}`)
  await page.getByRole('heading', { level: 1, name: doomed.title }).waitFor()
  // The whole page is there: its version history comes after the frame.
  await page.getByRole('heading', { name: 'Versions' }).waitFor()
  assert.equal(await page.getByRole('button', { name: strings.en.open }).count(), 0, 'no Delete deck button')
  assert.equal(await page.locator('.deck-delete-control').count(), 0, 'no delete control at all')
  assertNoErrors(logged)
})

browserTest(
  'the owner deletes the deck from its page; an open frame then fails like a revoked share link',
  async (page, context) => {
    const { owner, doomed, kept } = w()
    await signInBrowser(context, owner.username, owner.password)
    const logged = await watch(page)

    // (c) Another tab of the owner has the deck open; reloading its frame
    // works before the delete.
    const other = await context.newPage()
    const otherLogged = await watch(other)
    await openDeck(other, `/decks/${doomed.id}`)
    const otherFrame = deckFrame(other)
    const target = reloadTarget(otherFrame)
    assert.equal((await navigateFrame(otherFrame, target)).status, 200, "before the delete, the open frame's next navigation works")
    await settled(otherFrame)

    // A frame of another deck opened through a share link, which is then
    // revoked: what a frame that may no longer see its deck gets.
    const revoked = await inContext({}, async (signedOut) => {
      const link = await shareLink(kept, owner)
      const shared = await signedOut.newPage()
      const sharedLogged = await watch(shared)
      await openDeck(shared, link.path)
      const frame = deckFrame(shared)
      const revokedTarget = reloadTarget(frame)
      assert.equal((await navigateFrame(frame, revokedTarget)).status, 200, 'before the revoke, the shared frame works')
      await settled(frame)
      const res = await api(`/api/decks/${kept.id}/links/${link.id}`, { token: owner.token }, { method: 'DELETE' })
      assert.equal(res.status, 204, 'the owner revokes the link')
      const got = await navigateFrame(frame, revokedTarget)
      assertNoErrors(sharedLogged, [revokedTarget])
      return got
    })
    assert.equal(revoked.status, 404, "a revoked link's frame gets a 404")

    // (d) The owner deletes from the deck page.
    const deletes: string[] = []
    page.on('request', (r) => {
      if (r.method() === 'DELETE') deletes.push(new URL(r.url()).pathname)
    })
    await openDeck(page, `/decks/${doomed.id}`)
    await page.getByRole('button', { name: strings.en.open }).click()
    const dialog = page.getByRole('dialog', { name: strings.en.title(doomed.title) })
    await dialog.waitFor({ state: 'visible' })
    const answered = page.waitForResponse((r) => r.request().method() === 'DELETE')
    answered.catch(() => {})
    await dialog.getByRole('button', { name: strings.en.confirm }).click()
    assert.equal((await answered).status(), 204, 'DELETE /api/decks/{id} answers 204')
    await page.waitForURL(`${p.appUrl}/`)
    // The list loaded (the deck that stays is there) without the deleted one.
    await page.locator(`a.deck-link[href="/decks/${kept.id}"]`).waitFor()
    assert.equal(await page.locator(`a.deck-link[href="/decks/${doomed.id}"]`).count(), 0, 'the deck list has no card of the deleted deck')
    assert.deepEqual(deletes, [`/api/decks/${doomed.id}`], 'one confirm sends one DELETE')
    const gone = await api(`/api/decks/${doomed.id}`, { token: owner.token })
    assert.equal(gone.status, 404, 'GET /api/decks/{id} for the owner is 404')
    const never = await api('/api/decks/0123456789abcdef', { token: owner.token })
    assert.deepEqual(gone.body, never.body, 'the deleted deck answers as a deck that never existed')

    // (e) The other tab's frame, on its next navigation.
    const after = await navigateFrame(otherFrame, target)
    assert.deepEqual(after, revoked, "the open frame gets the revoked share link frame's 404 and body")

    assertNoErrors(logged)
    assertNoErrors(otherLogged, [target])
  },
)

browserTest("the deleted deck's share link shows what an unknown link shows", async (page) => {
  const { doomedLink } = w()
  const logged = await watch(page)
  const unknown = `/s/${unique('unknown')}`
  const texts: string[] = []
  for (const path of [doomedLink, unknown]) {
    await page.goto(`${p.appUrl}${path}`)
    const heading = page.getByRole('heading', { level: 1, name: strings.en.notFound })
    await heading.waitFor()
    texts.push(await page.locator('main').innerText())
    assert.equal(await page.locator('iframe').count(), 0, `${path} has no frame`)
  }
  assert.equal(texts[0], texts[1], 'the two pages say the same')
  // Each page asks GET /api/shared/<token>, a 404 that Chrome logs.
  assertNoErrors(
    logged,
    [doomedLink, unknown].map((path) => `${p.appUrl}/api/shared/${path.slice('/s/'.length)}`),
  )
})

test("the admin's usage counts the delete once, from the screen", async () => {
  const { before } = w()
  const after = await eventually('the delete in the usage counts', async () => {
    const now = await deleteCounts()
    return now.screen > before.screen ? now : undefined
  })
  assert.deepEqual(after, { ...before, screen: before.screen + 1 }, 'screen one higher, CLI and MCP unchanged')
})

// SC-004: the control and its dialog in both languages and both themes. The
// dialog is closed with Cancel, so the deck stays.
for (const [locale, lang] of [
  ['en-US', 'en'],
  ['ja-JP', 'ja'],
] as const) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`screenshots of the delete control and its dialog, ${lang} ${colorScheme} (SC-004)`, async () => {
      const { owner, kept } = w()
      const s = strings[lang]
      const dir = join(product().outDir, 'screenshots')
      mkdirSync(dir, { recursive: true })
      await inContext({ locale, colorScheme }, async (context) => {
        await signInBrowser(context, owner.username, owner.password)
        const page = await context.newPage()
        const logged = await watch(page)
        await openDeck(page, `/decks/${kept.id}`)
        const open = page.getByRole('button', { name: s.open })
        await open.waitFor()
        await page.screenshot({ path: join(dir, `delete-${lang}-${colorScheme}-control.png`) })
        await open.click()
        const dialog = page.getByRole('dialog', { name: s.title(kept.title) })
        await dialog.waitFor({ state: 'visible' })
        // The dialog's rise animation has finished.
        await page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== 'running'))
        await page.screenshot({ path: join(dir, `delete-${lang}-${colorScheme}-confirm.png`) })
        await dialog.getByRole('button', { name: s.cancel }).click()
        await dialog.waitFor({ state: 'hidden' })
        assertNoErrors(logged)
      })
      assert.equal((await api(`/api/decks/${kept.id}`, { token: owner.token })).status, 200, 'Cancel keeps the deck')
    })
  }
}
=======
// Deleting with the CLI the product serves (npx <app>/cli/slidev-spot.tgz):
// an owner's `delete <id> --yes --json` removes the deck, which the API
// then answers as a deck that never existed, and counts one CLI delete; a
// deck of someone else's gets the same error as a random id and stays; and
// without --yes, with no terminal to ask on, nothing is deleted.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { test } from 'node:test'

import { admin, api, cli, newMember, salesPitch, unique, type Deck, type Member } from '../harness/product.ts'

// Publishes the sales-pitch build with the CLI as member and returns its id.
function published(member: Member): string {
  const deck = salesPitch()
  const run = cli(member.token, ['publish', deck.dir, '--prebuilt', deck.dist, '--name', unique('sales-pitch'), '--json'])
  assert.equal(run.status, 0, run.stderr)
  const { id } = JSON.parse(run.stdout) as { id: string }
  assert.match(id, /^[0-9a-f]{16}$/)
  return id
}

async function deleteCount(): Promise<{ screen: number; cli: number; mcp: number }> {
  const kpis = await api<{ weeks: { counts: Record<string, { screen: number; cli: number; mcp: number }> }[] }>('/api/admin/kpis', admin())
  assert.equal(kpis.status, 200)
  const sum = { screen: 0, cli: 0, mcp: 0 }
  for (const week of kpis.body.weeks) {
    const d = week.counts.delete
    if (d === undefined) continue
    sum.screen += d.screen
    sum.cli += d.cli
    sum.mcp += d.mcp
  }
  return sum
}

test('the owner deletes a deck with delete <id> --yes --json and it is gone', async () => {
  const owner = await newMember('deleter')
  const id = published(owner)
  const before = await deleteCount()

  const run = cli(owner.token, ['delete', id, '--yes', '--json'])
  assert.equal(run.status, 0, run.stderr)
  assert.deepEqual(JSON.parse(run.stdout), { id, deleted: true })
  assert.equal(run.stdout.split('\n').length, 2, run.stdout) // one line
  assert.equal(run.stderr, '')

  // The API answers as for a deck that never existed.
  const got = await api<{ error: { code: string } }>(`/api/decks/${id}`, { token: owner.token })
  assert.equal(got.status, 404)
  assert.equal(got.body.error.code, 'not_found')
  const never = await api<{ error: { code: string } }>(`/api/decks/${randomBytes(8).toString('hex')}`, { token: owner.token })
  assert.deepEqual([got.status, got.body], [never.status, never.body])
  const listed = await api<{ decks: Deck[] }>('/api/decks', { token: owner.token })
  assert.equal(listed.status, 200)
  assert.deepEqual(listed.body.decks.filter((d) => d.id === id), [])

  // The deletion is counted once, as the CLI's (an ssp_ token).
  const after = await deleteCount()
  assert.deepEqual(after, { ...before, cli: before.cli + 1 })

  // Deleting it again is the error for a missing deck.
  const again = cli(owner.token, ['delete', id, '--yes', '--json'])
  assert.equal(again.status, 1, again.stderr)
  assert.equal((JSON.parse(again.stdout) as { error: { code: string } }).error.code, 'not_found')
})

test("someone else's deck gets the same error as a random id and stays", async () => {
  const owner = await newMember('owner')
  const other = await newMember('other')
  const id = published(owner)
  const random = randomBytes(8).toString('hex')

  const theirs = cli(other.token, ['delete', id, '--yes', '--json'])
  const missing = cli(other.token, ['delete', random, '--yes', '--json'])
  assert.equal(theirs.status, 1, theirs.stderr)
  assert.equal(missing.status, 1, missing.stderr)
  const error = JSON.parse(theirs.stdout) as { error: { code: string; message: string } }
  assert.equal(error.error.code, 'not_found')
  // The message names the id it was given; with that swapped the two are
  // the same, byte for byte.
  assert.equal(theirs.stdout, missing.stdout.replaceAll(random, id))
  assert.equal(theirs.stderr, missing.stderr.replaceAll(random, id))

  const kept = await api<Deck>(`/api/decks/${id}`, { token: owner.token })
  assert.equal(kept.status, 200)
  assert.equal(kept.body.id, id)
})

test('without --yes and no terminal, delete exits 2 and deletes nothing', async () => {
  const owner = await newMember('asker')
  const id = published(owner)

  // spawnSync gives the CLI pipes, not a terminal, so it cannot ask.
  const json = cli(owner.token, ['delete', id, '--json'])
  assert.equal(json.status, 2, json.stderr)
  assert.equal((JSON.parse(json.stdout) as { error: { code: string } }).error.code, 'usage')
  const text = cli(owner.token, ['delete', id])
  assert.equal(text.status, 2, text.stderr)
  assert.equal(text.stdout, '')
  assert.match(text.stderr, /^slidev-spot: .*--yes/m)

  const kept = await api<Deck>(`/api/decks/${id}`, { token: owner.token })
  assert.equal(kept.status, 200)
  assert.equal(kept.body.id, id)
})
>>>>>>> origin/main
