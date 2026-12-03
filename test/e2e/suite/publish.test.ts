// Publishing: the CLI the product serves (npx <app>/cli/slidev-spot.tgz)
// publishes a prebuilt Slidev deck and republishing adds its next version; the API
// answers 201 for a new deck and 200 for a replaced one.
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { api, cli, fixture, newMember, publish, salesPitch, unique, type Deck } from '../harness/product.ts'

test('the CLI publishes a prebuilt deck and republishing adds its next version', async () => {
  const member = await newMember('publisher')
  const deck = salesPitch()
  const name = unique('sales-pitch')
  const title = 'Lumen Analytics — 導入のご提案'

  // The CLI publishes <dir>; --prebuilt uploads its built SPA without
  // running slidev build. Text mode: the deck's URL alone on stdout, one
  // line on stderr saying what was published.
  const first = cli(member.token, ['publish', deck.dir, '--prebuilt', deck.dist, '--name', name])
  assert.equal(first.status, 0, first.stderr)
  const lines = first.stdout.split('\n')
  assert.equal(lines.length, 2, first.stdout) // one line, ending in \n
  assert.equal(lines[1], '')
  assert.ok(first.stderr.split('\n').includes(`slidev-spot: published "${title}" as the new deck ${name} (version 1)`), first.stderr)

  const listed = await api<{ decks: Deck[] }>('/api/decks', { token: member.token })
  assert.equal(listed.status, 200)
  const found = listed.body.decks.filter((d) => d.name === name)
  assert.equal(found.length, 1)
  assert.equal(found[0]?.title, title)
  assert.equal(lines[0], found[0]?.url)
  assert.ok(lines[0]?.endsWith(`/decks/${found[0]?.id}`), lines[0])

  const again = cli(member.token, ['publish', deck.dir, '--prebuilt', deck.dist, '--name', name])
  assert.equal(again.status, 0, again.stderr)
  assert.equal(again.stdout, `${lines[0]}\n`)
  assert.ok(again.stderr.split('\n').includes(`slidev-spot: published "${title}" as version 2 of your deck ${name}`), again.stderr)
  const after = await api<{ decks: Deck[] }>('/api/decks', { token: member.token })
  assert.deepEqual(after.body.decks.filter((d) => d.name === name).map((d) => d.id), [found[0]?.id])
})

test('POST /api/decks answers 201 for a new deck and 200 when it replaces one', async () => {
  const member = await newMember('api-publisher')
  const name = unique('onboarding')
  const created = await publish({ token: member.token }, name, fixture('onboarding'))
  assert.equal(created.status, 201)
  assert.equal(created.body.title, 'Onboarding Handbook — 新人研修の手引き')
  assert.deepEqual(created.body.tags, ['onboarding', '研修'])

  const replaced = await publish({ token: member.token }, name, fixture('onboarding'))
  assert.equal(replaced.status, 200)
  assert.equal(replaced.body.id, created.body.id)
})
