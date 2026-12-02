// The decks origin is kept apart from the app: a deck's own JavaScript
// cannot use the app as its viewer, the decks origin never takes the app's
// session cookie, and with DECKS_URL on another host name than PUBLIC_URL
// the browser never even sends it there. The last runs on a second product
// that this file launches itself (harness/launch.ts).
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { join } from 'node:path'
import { test } from 'node:test'

import { browserTest } from '../harness/browser.ts'
import { running } from '../harness/context.ts'
import { freePort, launch, ledgerFile } from '../harness/launch.ts'
import { api, eventually, fixture, helpersFor, newMember, p, publish, signInBrowser, unique } from '../harness/product.ts'

const session = 'slidev_spot_session'
const appOrigin = new URL(p.appUrl).origin
const decksOrigin = new URL(p.decksUrl).origin

browserTest("a deck's JavaScript gets nothing from the app: its fetches fail with 403 and it cannot read the session cookie", async (page, context) => {
  const member = await newMember('probe')
  const deck = await publish({ token: member.token }, unique('probe'), fixture('probe'))
  assert.equal(deck.status, 201)
  await signInBrowser(context, member.username, member.password)
  const held = (await context.cookies(p.appUrl)).find((c) => c.name === session)
  assert.ok(held?.httpOnly, 'the browser holds the session cookie as the product set it')

  // What the browser sent and got, seen from Chrome's network log: a
  // fetch that CORS blocks has no response for the page or for playwright.
  const cdp = await context.newCDPSession(page)
  const requests = new Map<string, { url: string; documentURL: string }>()
  const answers = new Map<string, { status: number; headers: Record<string, string> }>()
  cdp.on('Network.requestWillBeSent', (e) => requests.set(e.requestId, { url: e.request.url, documentURL: e.documentURL }))
  cdp.on('Network.responseReceivedExtraInfo', (e) => answers.set(e.requestId, { status: e.statusCode, headers: e.headers }))
  await cdp.send('Network.enable')

  await page.goto(`${p.appUrl}/decks/${deck.body.id}`)
  const frame = page.frameLocator('iframe.frame')
  await frame.locator('body[data-done]').waitFor({ state: 'attached' })
  const read = async (id: string) => ((await frame.locator(`#${id}`).textContent()) ?? '').trim()
  assert.equal(await read('app'), appOrigin, 'the probe found the app that frames it')
  assert.equal(await read('me'), 'failed: TypeError', 'fetch(/api/me) from the deck fails')
  assert.equal(await read('decks'), 'failed: TypeError', 'fetch(/api/decks) from the deck fails')
  assert.doesNotMatch(await read('cookie'), new RegExp(session), "the deck's document.cookie has no session cookie")

  for (const path of ['/api/me', '/api/decks']) {
    const ids = [...requests].filter(([, r]) => r.url === `${appOrigin}${path}` && r.documentURL.startsWith(decksOrigin)).map(([id]) => id)
    assert.ok(ids.length > 0, `the deck's fetch of ${path} reached the network`)
    await eventually(`the app's answer to the deck's ${path}`, async () => (ids.every((id) => answers.has(id)) ? true : undefined))
    for (const id of ids) assert.equal(answers.get(id)?.status, 403, `the app refused the deck's ${path}`)
  }
  const toDecks = [...requests].filter(([, r]) => r.url.startsWith(decksOrigin))
  assert.ok(toDecks.length > 0, 'the browser requested the deck from the decks origin')
  await eventually("the decks origin's answers", async () => (toDecks.every(([id]) => answers.has(id)) ? true : undefined))
  for (const [id, r] of toDecks) {
    const headers = answers.get(id)?.headers
    assert.ok(headers, `the answer to ${r.url} was seen`)
    const setCookie = Object.entries(headers).find(([k]) => k.toLowerCase() === 'set-cookie')?.[1] ?? ''
    assert.doesNotMatch(setCookie, new RegExp(session), `${new URL(r.url).pathname} on the decks origin sets no session cookie`)
  }
})

test('the decks origin answers a valid session cookie alone as a missing deck, and never sets or echoes it', async () => {
  const member = await newMember('session')
  assert.equal((await publish({ token: member.token }, unique('onboarding'), fixture('onboarding'))).status, 201)
  assert.equal((await api('/api/me', { cookie: member.cookie })).status, 200, 'the session cookie is valid on the app')
  const value = member.cookie.slice(`${session}=`.length)

  const get = async (path: string, cookie?: string) => {
    const res = await fetch(`${p.decksUrl}${path}`, { headers: cookie === undefined ? {} : { cookie }, redirect: 'manual' })
    const headers = [...res.headers].filter(([k]) => k !== 'date' && k !== 'set-cookie')
    return { status: res.status, headers, setCookie: res.headers.getSetCookie(), body: await res.text() }
  }
  const missing = await get(`/missing-${randomBytes(4).toString('hex')}.txt`)
  assert.equal(missing.status, 404)
  for (const [what, cookie] of [
    ['the session cookie', member.cookie],
    ['the session token as the decks cookie', `slidev_spot_decks=${value}`],
  ] as const) {
    for (const path of ['/', '/index.html']) {
      const got = await get(path, cookie)
      assert.deepEqual(got.setCookie, [], `${path} with ${what} sets no cookie`)
      assert.deepEqual({ ...got, setCookie: [] }, { ...missing, setCookie: [] }, `${path} with ${what} answers as a missing deck`)
      assert.ok(!JSON.stringify(got).includes(value), `${path} with ${what} does not echo the session token`)
    }
  }
})

browserTest('with DECKS_URL on another host name than PUBLIC_URL, no request to the decks origin carries the session cookie', async (page, context) => {
  // A second product, its decks origin on 127.0.0.1 while the app is on
  // localhost: cookies are kept per host name, so the app's must stay home.
  const launched = await launch({
    target: p.target,
    admin: { username: 'admin', password: `e2e-${randomBytes(12).toString('base64url')}` },
    logFile: join(p.outDir, 'product-decks-host.log'),
    ledger: join(p.outDir, ledgerFile),
    decksHost: '127.0.0.1',
    // The image's README ports are the first product's.
    ports: p.target === 'image' ? { app: await freePort(), decks: await freePort() } : undefined,
  })
  try {
    const site = launched.site
    const other = helpersFor(running(site))
    const otherDecks = new URL(site.decksUrl).origin
    assert.notEqual(new URL(site.appUrl).hostname, new URL(site.decksUrl).hostname)

    const member = await other.newMember('host')
    const deck = await other.publish({ token: member.token }, unique('probe'), fixture('probe'))
    assert.equal(deck.status, 201)
    await other.signInBrowser(context, member.username, member.password)
    assert.ok((await context.cookies(site.appUrl)).some((c) => c.name === session), 'the browser holds the session cookie')

    const toDecks: Promise<{ url: string; cookie: string }>[] = []
    context.on('request', (r) => {
      if (new URL(r.url()).origin === otherDecks) toDecks.push(r.allHeaders().then((h) => ({ url: r.url(), cookie: h.cookie ?? '' })))
    })
    await page.goto(`${site.appUrl}/decks/${deck.body.id}`)
    const frame = page.frameLocator('iframe.frame')
    await frame.locator('body[data-done]').waitFor({ state: 'attached' })
    assert.equal(((await frame.locator('#me').textContent()) ?? '').trim(), 'failed: TypeError', 'fetch(/api/me) from the deck fails')

    const sent = await Promise.all(toDecks)
    assert.ok(sent.length > 0, 'the browser requested the deck from the decks origin')
    for (const r of sent) assert.doesNotMatch(r.cookie, new RegExp(session), `${new URL(r.url).pathname} on the decks origin carried the session cookie`)
    assert.ok(!(await context.cookies(site.decksUrl)).some((c) => c.name === session), 'the decks origin holds no session cookie')
  } finally {
    await launched.logs()
    await launched.stop()
  }
})
