// Viewing a deck: /decks/<id> frames the deck on the decks origin and the
// real Slidev build shows inside the frame. The time from navigating to the
// page until the deck's content is visible goes to measurements.json as
// deck_open_seconds.
import assert from 'node:assert/strict'

import { browserTest } from '../harness/browser.ts'
import { newMember, p, publish, salesPitch, unique } from '../harness/product.ts'

browserTest('a deck page frames the decks origin and the deck shows inside the frame', async (page, context) => {
  const member = await newMember('viewer')
  const published = await publish({ token: member.token }, unique('sales-pitch'), salesPitch())
  assert.equal(published.status, 201)
  const [name, value] = member.cookie.split('=') as [string, string]
  await context.addCookies([{ name, value, url: p.appUrl }])

  const started = performance.now()
  await page.goto(`${p.appUrl}/decks/${published.body.id}`)
  const frame = page.frameLocator('iframe.frame')
  await frame.getByRole('heading', { level: 1, name: 'Lumen Analytics' }).waitFor({ state: 'visible' })
  const seconds = (performance.now() - started) / 1000
  p.record('deck_open_seconds', seconds)
  process.stderr.write(`deck_open_seconds: ${seconds.toFixed(3)}\n`)

  await page.getByRole('heading', { level: 1, name: 'Lumen Analytics — 導入のご提案' }).waitFor()
  const src = (await page.locator('iframe.frame').getAttribute('src')) ?? ''
  assert.equal(new URL(src).origin, new URL(p.decksUrl).origin)
  const inner = page.frames().find((f) => f !== page.mainFrame())
  assert.ok(inner, 'the page has the deck frame')
  assert.equal(new URL(inner.url()).origin, new URL(p.decksUrl).origin)
})
