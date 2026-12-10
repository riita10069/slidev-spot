// Deleting a deck with the CLI the product serves (npx <app>/cli/slidev-spot.tgz),
// by its id and by the address of its page, and what is left afterwards.
// Each deck here is a copy of fixtures/onboarding whose slides.md carries a
// marker word of its own in the title and in the text, so a search hit or
// miss is about that deck only.
//
// Checked: before a delete the owner sees the deck through the API, a share
// link of it and MCP (search_decks, read_deck), so the checks fail when the
// assertions cannot see it at all; after it, every one of them answers as
// for a deck or a link that never existed. A member who is not the owner
// gets, in text and in JSON, exactly the output of a random id (with the id
// swapped) and the deck stays. An OAuth access token is refused with one 403
// whatever the id, by the API and by the CLI, and nothing is deleted.
//
// The commands, outputs and exit statuses of the delete by id and of the
// stranger's delete are printed with t.diagnostic, into the e2e log.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, test, type TestContext } from 'node:test'

import { api, cli, fixture, mcp, newMember, oauthToken, p, type CliRun, type Deck, type Member } from '../harness/product.ts'

// The CLI's messages in English, whatever the environment of the run says.
const english = { LC_ALL: undefined, LC_MESSAGES: undefined, LANG: 'en_US.UTF-8' }

// What every id given to the CLI is replaced with before outputs are compared.
const placeholder = '<deck-id>'

interface Published {
  id: string
  url: string
  title: string
  marker: string
}

// Every deck published here, with a token of its owner, for the after hook.
const left: { id: string; token: string }[] = []

const tmp = mkdtempSync(join(tmpdir(), 'slidev-spot-e2e-cli-delete-'))

after(async () => {
  for (const { id, token } of left) {
    const res = await api(`/api/decks/${id}`, { token }, { method: 'DELETE' })
    assert.ok(res.status === 204 || res.status === 404, `cleanup DELETE /api/decks/${id}: ${res.status}`)
  }
  rmSync(tmp, { recursive: true, force: true })
})

function randomId(): string {
  return randomBytes(8).toString('hex')
}

// The command line as it would be typed, for the log.
function shown(args: string[]): string {
  return ['npx', '--yes', `${p.appUrl}/cli/slidev-spot.tgz`, ...args].map((a) => (/^[\w@%+=:,./<>-]+$/.test(a) ? a : `'${a}'`)).join(' ')
}

function logRun(t: TestContext, who: string, args: string[], run: CliRun): void {
  t.diagnostic(`$ SLIDEV_SPOT_TOKEN=<${who}> ${shown(args)}`)
  t.diagnostic(`exit status: ${run.status}`)
  t.diagnostic(`stdout: ${JSON.stringify(run.stdout)}`)
  t.diagnostic(`stderr: ${JSON.stringify(run.stderr)}`)
}

// The run with the id it was given replaced by the placeholder.
function swapped(run: CliRun, id: string): CliRun {
  return { status: run.status, stdout: run.stdout.replaceAll(id, placeholder), stderr: run.stderr.replaceAll(id, placeholder) }
}

// Publishes a copy of fixtures/onboarding with the CLI as member: its title
// and its first page carry a marker word no other deck has.
function publishMarked(member: Member): Published {
  const marker = `gonemarker${randomBytes(6).toString('hex')}`
  const title = `Farewell ${marker} handbook`
  const source = fixture('onboarding')
  const dir = mkdtempSync(join(tmp, 'deck-'))
  cpSync(source.dist, join(dir, 'dist'), { recursive: true })
  const slides = readFileSync(source.slides, 'utf8')
    .replace(/^title: .*$/m, `title: ${title}`)
    .replace('# Welcome aboard', `# Welcome aboard\n\nThe ${marker} page says where the kit is.`)
  assert.ok(slides.includes(`title: ${title}`) && slides.includes(`The ${marker} page`), 'the marker is in the title and the text')
  writeFileSync(join(dir, 'slides.md'), slides)
  const run = cli(member.token, ['publish', dir, '--prebuilt', join(dir, 'dist'), '--name', `cli-delete-${marker}`, '--json'])
  assert.equal(run.status, 0, run.stderr)
  const deck = JSON.parse(run.stdout) as { id: string; url: string; title: string }
  assert.match(deck.id, /^[0-9a-f]{16}$/)
  left.push({ id: deck.id, token: member.token })
  assert.equal(deck.title, title)
  assert.equal(deck.url, `${p.appUrl}/decks/${deck.id}`)
  return { id: deck.id, url: deck.url, title, marker }
}

// A share link of the deck, made by its owner: the path /api/shared/<token>.
async function sharedPath(deck: Published, owner: Member): Promise<string> {
  const res = await api<{ url: string }>(`/api/decks/${deck.id}/links`, { token: owner.token }, { method: 'POST', json: { expiresIn: 3600 } })
  assert.equal(res.status, 201, `POST /api/decks/${deck.id}/links: ${JSON.stringify(res.body)}`)
  const token = new URL(res.body.url).pathname.split('/').at(-1) ?? ''
  assert.notEqual(token, '')
  return `/api/shared/${token}`
}

// What the owner sees of the deck before it is deleted: the checks after
// the delete mean something only if these see it.
async function assertVisible(deck: Published, owner: Member, link: string, oauth: string): Promise<void> {
  const got = await api<Deck>(`/api/decks/${deck.id}`, { token: owner.token })
  assert.equal(got.status, 200, `GET /api/decks/${deck.id}: ${JSON.stringify(got.body)}`)
  assert.equal(got.body.title, deck.title)
  const shared = await api<{ title?: string }>(link)
  assert.equal(shared.status, 200, `GET ${link}: ${JSON.stringify(shared.body)}`)
  assert.ok(JSON.stringify(shared.body).includes(deck.title), `GET ${link} names the deck: ${JSON.stringify(shared.body)}`)
  const found = await mcp(oauth, 'search_decks', { query: deck.marker })
  assert.equal(found.isError, false, found.text)
  const hits = (JSON.parse(found.text) as { decks: { id: string }[] }).decks
  assert.deepEqual(
    hits.map((d) => d.id),
    [deck.id],
    `search_decks ${deck.marker} finds the deck only`,
  )
  const read = await mcp(oauth, 'read_deck', { deck_id: deck.id })
  assert.equal(read.isError, false, read.text)
  assert.ok(read.text.includes(deck.marker), `read_deck has the deck's text: ${read.text.slice(0, 300)}`)
}

// After the delete: the API, the share link and MCP all answer as for a
// deck and a link that never existed.
async function assertGoneEverywhere(deck: Published, owner: Member, link: string, oauth: string): Promise<void> {
  const random = randomId()
  const got = await api(`/api/decks/${deck.id}`, { token: owner.token })
  const never = await api(`/api/decks/${random}`, { token: owner.token })
  assert.equal(got.status, 404)
  assert.deepEqual([got.status, got.body], [never.status, never.body], `GET /api/decks/${deck.id} is a random id's answer`)

  const listed = await api<{ decks: Deck[] }>('/api/decks', { token: owner.token })
  assert.equal(listed.status, 200)
  assert.deepEqual(
    listed.body.decks.filter((d) => d.id === deck.id),
    [],
    '/api/decks does not list it',
  )

  const shared = await api(link)
  const unknown = await api(`/api/shared/${randomBytes(24).toString('base64url')}`)
  assert.notEqual(shared.status, 200)
  assert.deepEqual([shared.status, shared.body], [unknown.status, unknown.body], `GET ${link} is an unknown link's answer`)

  for (const query of [deck.marker, deck.title]) {
    const found = await mcp(oauth, 'search_decks', { query })
    assert.equal(found.isError, false, found.text)
    for (const word of [deck.id, deck.title, deck.marker]) {
      assert.ok(!found.text.includes(word), `search_decks ${JSON.stringify(query)} has no ${JSON.stringify(word)}: ${found.text}`)
    }
  }

  const read = await mcp(oauth, 'read_deck', { deck_id: deck.id })
  const readNever = await mcp(oauth, 'read_deck', { deck_id: random })
  assert.equal(read.isError, true, read.text)
  assert.deepEqual(read, { ...readNever, text: readNever.text.replaceAll(random, deck.id) }, 'read_deck is a random id’s answer')
}

// The checks of a delete by the owner: the deck is visible, `delete <target>
// --yes` exits 0 with the done message and the id, and it is gone.
async function deleteAndCheck(t: TestContext, by: (deck: Published) => string, log: boolean): Promise<void> {
  const owner = await newMember('cli-deleter')
  const oauth = await oauthToken(owner)
  const deck = publishMarked(owner)
  const link = await sharedPath(deck, owner)
  await assertVisible(deck, owner, link, oauth)

  const args = ['delete', by(deck), '--yes']
  const run = cli(owner.token, args, english)
  if (log) logRun(t, 'owner ssp_ token', args, run)
  assert.equal(run.status, 0, run.stderr)
  assert.equal(run.stdout, `${deck.id}\n`)
  assert.equal(run.stderr, `slidev-spot: deleted the deck ${deck.id} with all its versions, share links and views\n`)

  await assertGoneEverywhere(deck, owner, link, oauth)
}

test('delete by id: delete <id> --yes removes the deck everywhere', async (t) => {
  await deleteAndCheck(t, (deck) => deck.id, true)
})

test('delete by URL: delete <app>/decks/<id> --yes removes the deck everywhere', async (t) => {
  await deleteAndCheck(t, (deck) => `${p.appUrl}/decks/${deck.id}`, false)
})

test("stranger equals missing: another member's delete of the owner's deck is a random id's, and the deck stays", async (t) => {
  const owner = await newMember('cli-owner')
  const stranger = await newMember('cli-stranger')
  const deck = publishMarked(owner)
  const random = randomId()

  for (const json of [false, true]) {
    const mode = json ? ['--json'] : []
    const theirsArgs = ['delete', deck.id, '--yes', ...mode]
    const missingArgs = ['delete', random, '--yes', ...mode]
    const theirs = cli(stranger.token, theirsArgs, english)
    const missing = cli(stranger.token, missingArgs, english)
    logRun(t, "stranger's ssp_ token", theirsArgs, theirs)
    logRun(t, "stranger's ssp_ token", missingArgs, missing)

    assert.equal(theirs.status, 1, theirs.stderr)
    assert.equal(missing.status, 1, missing.stderr)
    assert.deepEqual(swapped(theirs, deck.id), swapped(missing, random), 'the same output, but for the id')

    const message = `${p.appUrl} has no deck ${placeholder} of yours: check the id or the address (only a deck's owner can delete it)`
    const out = swapped(theirs, deck.id)
    if (json) {
      assert.equal(out.stderr, '')
      assert.deepEqual(JSON.parse(out.stdout), { error: { code: 'not_found', message } })
    } else {
      assert.equal(out.stdout, '')
      assert.equal(out.stderr, `slidev-spot: ${message}\n`)
    }
  }

  const kept = await api<Deck>(`/api/decks/${deck.id}`, { token: owner.token })
  assert.equal(kept.status, 200)
  assert.equal(kept.body.id, deck.id)
  const read = await mcp(await oauthToken(owner), 'read_deck', { deck_id: deck.id })
  assert.equal(read.isError, false, read.text)
  assert.ok(read.text.includes(deck.marker), read.text.slice(0, 300))
})

test('OAuth tokens cannot delete, and the 403 says nothing', async () => {
  const owner = await newMember('oauth-owner')
  const other = await newMember('oauth-other')
  const own = publishMarked(owner)
  const theirs = publishMarked(other)
  const random = randomId()
  const oauth = await oauthToken(owner)
  const ids = [own.id, theirs.id, random]

  // The API: one 403, byte for byte, whatever the id.
  const bodies: string[] = []
  for (const id of ids) {
    const res = await api<{ error: { code: string } }>(`/api/decks/${id}`, { token: oauth }, { method: 'DELETE' })
    assert.equal(res.status, 403, `DELETE /api/decks/${id} with an OAuth token: ${JSON.stringify(res.body)}`)
    assert.equal(res.body.error.code, 'forbidden')
    const raw = await fetch(`${p.appUrl}/api/decks/${id}`, { method: 'DELETE', headers: { authorization: `Bearer ${oauth}` } })
    assert.equal(raw.status, 403)
    bodies.push(await raw.text())
  }
  assert.equal(bodies[1], bodies[0])
  assert.equal(bodies[2], bodies[0])

  // The CLI: the same exit status and output for the three, but for the id.
  const runs = ids.map((id) => swapped(cli(oauth, ['delete', id, '--yes'], english), id))
  for (const run of runs) assert.deepEqual(run, runs[0])
  const first = runs[0]
  assert.ok(first)
  assert.equal(first.status, 1, first.stderr)
  assert.equal(first.stdout, '')
  assert.equal(
    first.stderr,
    `slidev-spot: ${p.appUrl} refused to delete ${placeholder} with this token: deleting needs a personal API token from ${p.appUrl}/settings (an OAuth access token is refused)\n`,
  )

  // Nothing was deleted.
  for (const [deck, member] of [
    [own, owner],
    [theirs, other],
  ] as const) {
    const kept = await api<Deck>(`/api/decks/${deck.id}`, { token: member.token })
    assert.equal(kept.status, 200, `GET /api/decks/${deck.id} by its owner`)
    assert.equal(kept.body.id, deck.id)
  }
})
