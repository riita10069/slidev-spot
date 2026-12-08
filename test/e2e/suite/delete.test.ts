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
