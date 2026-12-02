// Search in English and Japanese, the three ways in: the home page's search
// box (/?q=, /?tag=), GET /api/decks?q= and ?tag= with snippets, and the
// CLI's search. Each test makes its own user, who publishes the two fixtures
// and the sales-pitch deck, and searches only what that user can see.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Page } from 'playwright-core'

import { browserTest } from '../harness/browser.ts'
import { api, cli, eventually, fixture, newMember, p, publish, salesPitch, unique, type Deck } from '../harness/product.ts'

const titles = {
  onboarding: 'Onboarding Handbook — 新人研修の手引き',
  roadmap: 'Product Roadmap — 製品ロードマップ',
  salesPitch: 'Lumen Analytics — 導入のご提案',
}

type Member = Awaited<ReturnType<typeof newMember>>

async function searcher(): Promise<Member> {
  const member = await newMember('searcher')
  for (const [name, files] of [
    [unique('onboarding'), fixture('onboarding')],
    [unique('roadmap'), fixture('roadmap')],
    [unique('sales-pitch'), salesPitch()],
  ] as const) {
    const res = await publish({ token: member.token }, name, files)
    assert.equal(res.status, 201, `publishing ${name}`)
  }
  return member
}

// GET /api/decks?<query> as member.
async function find(member: Member, query: string): Promise<Deck[]> {
  const res = await api<{ decks: Deck[] }>(`/api/decks?${query}`, { token: member.token })
  assert.equal(res.status, 200)
  return res.body.decks
}

test('GET /api/decks?q= finds a Japanese substring, with the snippet around it', async () => {
  const member = await searcher()
  const found = await find(member, `q=${encodeURIComponent('導入')}`)
  assert.deepEqual(found.map((d) => d.title).sort(), [titles.salesPitch, titles.roadmap].sort())
  for (const d of found) assert.match(d.snippet ?? '', /導入/, d.title)
  const roadmap = found.find((d) => d.title === titles.roadmap)
  assert.match(roadmap?.snippet ?? '', /導入企業を二倍に/)

  assert.deepEqual((await find(member, `q=${encodeURIComponent('研修')}`)).map((d) => d.title), [titles.onboarding])
})

test('GET /api/decks?q= finds an English part of a word, any case', async () => {
  const member = await searcher()
  const found = await find(member, 'q=MILEST')
  assert.deepEqual(found.map((d) => d.title), [titles.roadmap])
  assert.match(found[0]?.snippet ?? '', /milestones/i)
  assert.deepEqual((await find(member, 'q=handbo')).map((d) => d.title), [titles.onboarding])
  assert.deepEqual(await find(member, 'q=zebra-nowhere'), [])
})

test('GET /api/decks?tag= keeps only the decks with that tag, English or Japanese', async () => {
  const member = await searcher()
  assert.deepEqual((await find(member, 'tag=planning')).map((d) => d.title), [titles.roadmap])
  assert.deepEqual((await find(member, `tag=${encodeURIComponent('営業')}`)).map((d) => d.title), [titles.salesPitch])
  assert.deepEqual((await find(member, `tag=onboarding&q=${encodeURIComponent('導入')}`)).map((d) => d.title), [])
})

// The titles of the result cards once the page settled on them.
async function resultTitles(page: Page, want: string[]): Promise<void> {
  await eventually(`results ${JSON.stringify(want)}`, async () => {
    if ((await page.locator('.results.refreshing').count()) > 0) return undefined
    const got = await page.locator('.results .deck-card .title').allTextContents()
    return JSON.stringify(got.map((t) => t.trim()).sort()) === JSON.stringify([...want].sort()) ? got : undefined
  })
}

browserTest('the home search box finds English and Japanese words and filters by tag', async (page, context) => {
  const member = await searcher()
  const [name, value] = member.cookie.split('=') as [string, string]
  await context.addCookies([{ name, value, url: p.appUrl }])

  await page.goto(`${p.appUrl}/?q=${encodeURIComponent('導入')}`)
  await resultTitles(page, [titles.roadmap, titles.salesPitch])
  assert.equal(await page.getByRole('searchbox', { name: 'Search decks' }).inputValue(), '導入')
  await page.locator('.results .deck-card .snippet').filter({ hasText: '導入企業を二倍に' }).waitFor()

  // Typing in the box writes the address.
  const box = page.getByRole('searchbox', { name: 'Search decks' })
  await box.fill('milest')
  await box.press('Enter')
  await page.waitForURL((url) => url.searchParams.get('q') === 'milest')
  await resultTitles(page, [titles.roadmap])

  await box.fill('zebra-nowhere')
  await box.press('Enter')
  await page.getByText('No decks found').waitFor()

  await page.goto(`${p.appUrl}/?tag=${encodeURIComponent('研修')}`)
  await page.getByRole('heading', { name: 'Tagged 研修' }).waitFor()
  await resultTitles(page, [titles.onboarding])
})

test("the CLI's search finds Japanese and English words and filters by tag", async () => {
  const { token } = await searcher()
  const ja = cli(token, ['search', '導入'])
  assert.equal(ja.status, 0, ja.stderr)
  const heads = (out: string) => out.split('\n').filter((l) => l !== '' && !l.startsWith(' '))
  assert.deepEqual(heads(ja.stdout).sort(), [`${titles.roadmap} [roadmap, planning]`, `${titles.salesPitch} [sales, proposal, 営業]`].sort())
  assert.match(ja.stdout, /\n {2}.*導入企業を二倍に/)

  const en = cli(token, ['search', 'handbo'])
  assert.equal(en.status, 0, en.stderr)
  assert.deepEqual(heads(en.stdout), [`${titles.onboarding} [onboarding, 研修]`])

  const tagged = cli(token, ['search', '--tag', 'planning'])
  assert.equal(tagged.status, 0, tagged.stderr)
  assert.deepEqual(heads(tagged.stdout), [`${titles.roadmap} [roadmap, planning]`])

  const none = cli(token, ['search', 'zebra-nowhere'])
  assert.equal(none.status, 0, none.stderr)
  assert.equal(none.stdout, '')
  assert.match(none.stderr, /no decks match/)
})
