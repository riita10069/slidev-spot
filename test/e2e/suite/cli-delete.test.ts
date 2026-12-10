// Deleting a deck with the CLI the product serves (npx <app>/cli/slidev-spot.tgz),
// by its id and by the address of its page, and what is left afterwards.
// Each deck here is a copy of fixtures/onboarding whose slides.md carries a
// marker word of its own in the title and in the text, so a search hit or
// miss is about that deck only.
//
// Checked: before a delete the owner sees the deck through the API, a share
// link of it, the decks origin (the deck's SPA, opened with the frame URL of
// the API and of the share link, as a viewer's frame opens it, and with the
// decks cookie that sets) and MCP (search_decks, read_deck), so the checks
// fail when the assertions cannot see it at all; after it, every one of them
// answers as for a deck or a link that never existed. A member who is not the owner
// gets, in text and in JSON, exactly the output of a random id (with the id
// swapped) and the deck stays. An OAuth access token is refused with one 403
// whatever the id by the API, and nothing is deleted. The CLI sends any
// token as it is given (cli/src checks no ssp_ prefix: it only masks
// ssp_-shaped text in what it prints), so each CLI delete with an OAuth
// token here proves that the server's 403 reaches the user, not that the
// CLI refuses before sending.
//
// On a terminal (a pseudo-terminal) delete names the deck and asks: n
// keeps it, y deletes it. Without a terminal and without --yes it refuses
// with the usage error and asks nothing. The text-form message of each of
// these cases, and of the not-found and forbidden refusals, is checked word
// for word in English (LANG=en_US.UTF-8) and in Japanese (LANG=ja_JP.UTF-8),
// against the strings of cli/src/i18n.ts written out here. The admin's delete counts
// (GET /api/admin/kpis) do not move for any refused or unanswered delete,
// and one delete --yes adds exactly one to the CLI's. That check is exact
// because nothing else deletes meanwhile: harness/run.ts runs the suite files
// one after another, each in its own `node --test`, and node:test runs the
// top-level tests of a file one at a time.
//
// The commands, outputs and exit statuses of the delete by id (with what the
// API, the share link, the decks origin and MCP answer before and after it),
// of the stranger's delete and of the counting are printed with
// t.diagnostic, into the e2e log.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, test, type TestContext } from 'node:test'

import { admin, api, cli, cliOnTerminal, fixture, mcp, newMember, oauthToken, p, type CliRun, type Deck, type EnvChanges, type Member } from '../harness/product.ts'
import type { TerminalRun } from '../harness/terminal.ts'

// The CLI's messages in English, whatever the environment of the run says.
const english = { LC_ALL: undefined, LC_MESSAGES: undefined, LANG: 'en_US.UTF-8' }
// And in Japanese.
const japanese = { LC_ALL: undefined, LC_MESSAGES: undefined, LANG: 'ja_JP.UTF-8' }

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

// Writes a line into the e2e log, or nowhere.
type Note = (line: string) => void

// A request to the decks origin and its answer, without the Date header.
interface DecksAnswer {
  status: number
  headers: string[][]
  setCookie: string[]
  body: string
}

async function decksGet(url: string, cookie?: string): Promise<DecksAnswer> {
  assert.equal(new URL(url).origin, new URL(p.decksUrl).origin, `${hidden(url)} is on the decks origin`)
  const res = await fetch(url, { headers: cookie === undefined ? {} : { cookie }, redirect: 'manual' })
  return {
    status: res.status,
    headers: [...res.headers].filter(([k]) => k !== 'date' && k !== 'set-cookie'),
    setCookie: res.headers.getSetCookie(),
    body: await res.text(),
  }
}

// A frame URL for the log: its grant is a credential.
function hidden(url: string): string {
  return url.replace(/spot_grant=[^&]+/, 'spot_grant=…')
}

function brief(a: DecksAnswer): string {
  return `${a.status}, set-cookie ${JSON.stringify(a.setCookie.map((c) => c.split('=')[0]))}, body ${JSON.stringify(a.body.slice(0, 80))}`
}

// The same frame URL with the deck id in its grant swapped for id. The
// decks origin knows a deck only by a grant the app signed, and the app signs
// none for an id that never existed; this one keeps the deleted deck's
// signature, which then no longer holds. It is how a random id's request to
// the decks origin looks.
function frameOf(frameUrl: string, id: string): string {
  const u = new URL(frameUrl)
  const [payload, signature] = (u.searchParams.get('spot_grant') ?? '').split('.')
  assert.ok(payload && signature, `${hidden(frameUrl)} has a signed spot_grant`)
  const claims = JSON.parse(Buffer.from(payload, 'base64url').toString('utf8')) as { d: string }
  assert.notEqual(claims.d, id)
  u.searchParams.set('spot_grant', `${Buffer.from(JSON.stringify({ ...claims, d: id })).toString('base64url')}.${signature}`)
  return u.toString()
}

// How the owner and a holder of the share link open the deck's SPA on the
// decks origin: the frame URLs the API and the share link gave, and the
// decks cookie the owner's frame URL set.
interface Frames {
  owner: string
  shared: string
  cookie: string
}

// What the owner sees of the deck before it is deleted: the checks after
// the delete mean something only if these see it.
async function assertVisible(deck: Published, owner: Member, link: string, oauth: string, note: Note): Promise<Frames> {
  const got = await api<Deck>(`/api/decks/${deck.id}`, { token: owner.token })
  assert.equal(got.status, 200, `GET /api/decks/${deck.id}: ${JSON.stringify(got.body)}`)
  assert.equal(got.body.title, deck.title)
  note(`before: GET /api/decks/${deck.id} -> ${got.status}, title ${JSON.stringify(got.body.title)}`)
  const shared = await api<{ title?: string; frameUrl?: string }>(link)
  assert.equal(shared.status, 200, `GET ${link}: ${JSON.stringify(shared.body)}`)
  assert.ok(JSON.stringify(shared.body).includes(deck.title), `GET ${link} names the deck: ${JSON.stringify(shared.body)}`)
  note(`before: GET /api/shared/<link> -> ${shared.status}, title ${JSON.stringify(shared.body.title)}`)

  // The deck's SPA on the decks origin, as the frame of the deck page and
  // of the share link page loads it: its index.html is the published one.
  const index = readFileSync(join(fixture('onboarding').dist, 'index.html'), 'utf8')
  const frames: Frames = { owner: got.body.frameUrl ?? '', shared: shared.body.frameUrl ?? '', cookie: '' }
  const opened = await decksGet(frames.owner)
  assert.equal(opened.status, 200, `the owner's frame URL ${hidden(frames.owner)}: ${brief(opened)}`)
  assert.equal(opened.body, index, "the owner's frame URL serves the deck's index.html")
  frames.cookie = opened.setCookie.map((c) => c.split(';')[0] ?? '').find((c) => c.startsWith('slidev_spot_decks=')) ?? ''
  assert.notEqual(frames.cookie, '', "the owner's frame URL sets the decks cookie")
  note(`before: decks origin GET ${hidden(frames.owner)} (the owner's frame URL) -> ${brief(opened)}`)
  const byCookie = await decksGet(`${p.decksUrl}/`, frames.cookie)
  assert.equal(byCookie.status, 200, `the decks cookie on ${p.decksUrl}/: ${brief(byCookie)}`)
  assert.equal(byCookie.body, index)
  note(`before: decks origin GET ${p.decksUrl}/ with the owner's decks cookie -> ${brief(byCookie)}`)
  const openedShared = await decksGet(frames.shared)
  assert.equal(openedShared.status, 200, `the share link's frame URL ${hidden(frames.shared)}: ${brief(openedShared)}`)
  assert.equal(openedShared.body, index, "the share link's frame URL serves the deck's index.html")
  note(`before: decks origin GET ${hidden(frames.shared)} (the share link's frame URL) -> ${brief(openedShared)}`)

  const found = await mcp(oauth, 'search_decks', { query: deck.marker })
  assert.equal(found.isError, false, found.text)
  const hits = (JSON.parse(found.text) as { decks: { id: string }[] }).decks
  assert.deepEqual(
    hits.map((d) => d.id),
    [deck.id],
    `search_decks ${deck.marker} finds the deck only`,
  )
  note(`before: MCP search_decks ${JSON.stringify({ query: deck.marker })} -> ids ${JSON.stringify(hits.map((d) => d.id))}`)
  const read = await mcp(oauth, 'read_deck', { deck_id: deck.id })
  assert.equal(read.isError, false, read.text)
  assert.ok(read.text.includes(deck.marker), `read_deck has the deck's text: ${read.text.slice(0, 300)}`)
  note(`before: MCP read_deck ${JSON.stringify({ deck_id: deck.id })} -> isError false, has the marker`)
  return frames
}

// After the delete: the API, the share link, the decks origin and MCP all
// answer as for a deck and a link that never existed.
async function assertGoneEverywhere(deck: Published, owner: Member, link: string, oauth: string, frames: Frames, note: Note): Promise<void> {
  const random = randomId()
  const got = await api(`/api/decks/${deck.id}`, { token: owner.token })
  const never = await api(`/api/decks/${random}`, { token: owner.token })
  assert.equal(got.status, 404)
  assert.deepEqual([got.status, got.body], [never.status, never.body], `GET /api/decks/${deck.id} is a random id's answer`)
  note(`after: GET /api/decks/${deck.id} -> ${got.status} ${JSON.stringify(got.body)}; a random id -> ${never.status} ${JSON.stringify(never.body)}`)

  const listed = await api<{ decks: Deck[] }>('/api/decks', { token: owner.token })
  assert.equal(listed.status, 200)
  assert.deepEqual(
    listed.body.decks.filter((d) => d.id === deck.id),
    [],
    '/api/decks does not list it',
  )
  note(`after: GET /api/decks -> ${listed.status}, ${listed.body.decks.length} decks, none of them ${deck.id}`)

  const shared = await api(link)
  const unknown = await api(`/api/shared/${randomBytes(24).toString('base64url')}`)
  assert.notEqual(shared.status, 200)
  assert.deepEqual([shared.status, shared.body], [unknown.status, unknown.body], `GET ${link} is an unknown link's answer`)
  note(`after: GET /api/shared/<link> -> ${shared.status} ${JSON.stringify(shared.body)}; an unknown link -> ${unknown.status} ${JSON.stringify(unknown.body)}`)

  // The decks origin: each request that opened the SPA before gets exactly
  // what the same request for a random id gets, the one 404 without a
  // cookie. The cookie alone names no deck: it gets that 404 too.
  const requests: [string, string, string | undefined][] = [
    ["the owner's frame URL", frames.owner, undefined],
    ["the owner's frame URL with the decks cookie", frames.owner, frames.cookie],
    ["the share link's frame URL", frames.shared, undefined],
  ]
  for (const [what, url, cookie] of requests) {
    const after = await decksGet(url, cookie)
    const randomAnswer = await decksGet(frameOf(url, random), cookie)
    assert.equal(randomAnswer.status, 404, `${what} for a random id: ${brief(randomAnswer)}`)
    assert.deepEqual(randomAnswer.setCookie, [], `${what} for a random id sets no cookie`)
    assert.deepEqual(after, randomAnswer, `the decks origin: ${what} is a random id's answer`)
    note(`after: decks origin GET ${hidden(url)} (${what}) -> ${brief(after)}; for a random id -> ${brief(randomAnswer)}`)
  }
  const byCookie = await decksGet(`${p.decksUrl}/`, frames.cookie)
  const noCookie = await decksGet(`${p.decksUrl}/`)
  assert.equal(noCookie.status, 404)
  assert.deepEqual(byCookie, noCookie, `the decks origin: ${p.decksUrl}/ with the decks cookie is the answer without one`)
  note(`after: decks origin GET ${p.decksUrl}/ with the owner's decks cookie -> ${brief(byCookie)}; without a cookie -> ${brief(noCookie)}`)

  for (const query of [deck.marker, deck.title]) {
    const found = await mcp(oauth, 'search_decks', { query })
    assert.equal(found.isError, false, found.text)
    for (const word of [deck.id, deck.title, deck.marker]) {
      assert.ok(!found.text.includes(word), `search_decks ${JSON.stringify(query)} has no ${JSON.stringify(word)}: ${found.text}`)
    }
    note(`after: MCP search_decks ${JSON.stringify({ query })} -> isError ${found.isError}, ${JSON.stringify(found.text)}`)
  }

  const read = await mcp(oauth, 'read_deck', { deck_id: deck.id })
  const readNever = await mcp(oauth, 'read_deck', { deck_id: random })
  assert.equal(read.isError, true, read.text)
  assert.deepEqual(read, { ...readNever, text: readNever.text.replaceAll(random, deck.id) }, 'read_deck is a random id’s answer')
  note(`after: MCP read_deck ${JSON.stringify({ deck_id: deck.id })} -> isError ${read.isError}, ${JSON.stringify(read.text)}; a random id -> isError ${readNever.isError}, ${JSON.stringify(readNever.text)}`)
}

// The checks of a delete by the owner: the deck is visible, `delete <target>
// --yes` exits 0 with the done message and the id, and it is gone.
async function deleteAndCheck(t: TestContext, by: (deck: Published) => string, log: boolean): Promise<void> {
  const owner = await newMember('cli-deleter')
  const oauth = await oauthToken(owner)
  const deck = publishMarked(owner)
  const link = await sharedPath(deck, owner)
  const note: Note = log ? (line) => t.diagnostic(line) : () => {}
  const frames = await assertVisible(deck, owner, link, oauth, note)

  const args = ['delete', by(deck), '--yes']
  const run = cli(owner.token, args, english)
  if (log) logRun(t, 'owner ssp_ token', args, run)
  assert.equal(run.status, 0, run.stderr)
  assert.equal(run.stdout, `${deck.id}\n`)
  assert.equal(run.stderr, `slidev-spot: deleted the deck ${deck.id} with all its versions, share links and views\n`)

  await assertGoneEverywhere(deck, owner, link, oauth, frames, note)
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

test("OAuth tokens cannot delete: the API's one 403 whatever the id, and the server's 403 reaches the CLI's user", async () => {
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

  // The CLI sends the OAuth token as it is: the server's 403 reaches the
  // user, with the same exit status and output for the three, but for the id.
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

// What a terminal showed, as lines of text: the CLI's readline writes
// escapes that move the cursor (\x1b[1G, \x1b[0J) around its question, and
// the terminal ends lines with \r\n.
function plain(run: TerminalRun): string {
  // eslint-disable-next-line no-control-regex
  return run.output.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, '').replace(/\r\n?/g, '\n')
}

function logTerminal(t: TestContext, who: string, args: string[], answer: string, run: TerminalRun): void {
  t.diagnostic(`$ SLIDEV_SPOT_TOKEN=<${who}> ${shown(args)}   (on a terminal, answered ${JSON.stringify(answer)})`)
  t.diagnostic(`exit status: ${run.status}`)
  t.diagnostic(`terminal: ${JSON.stringify(plain(run))}`)
}

async function assertKept(deck: Published, owner: Member): Promise<void> {
  const kept = await api<Deck>(`/api/decks/${deck.id}`, { token: owner.token })
  assert.equal(kept.status, 200, `GET /api/decks/${deck.id}: ${JSON.stringify(kept.body)}`)
  assert.equal(kept.body.id, deck.id)
}

async function assertDeleted(deck: Published, owner: Member): Promise<void> {
  const got = await api(`/api/decks/${deck.id}`, { token: owner.token })
  assert.equal(got.status, 404, `GET /api/decks/${deck.id}: ${JSON.stringify(got.body)}`)
}

// The CLI's messages, as cli/src/i18n.ts has them in each language, with the
// server's address, the deck's title and its id put in.
interface Messages {
  confirm(title: string, id: string): string
  notConfirmed(id: string): string
  done(id: string): string
  notFound(id: string): string
  needsYes: string
  forbidden(id: string): string
}

const messages: Record<'en' | 'ja', Messages> = {
  en: {
    confirm: (title, id) => `delete "${title}" (${id}) with all its versions, share links and views? This cannot be undone. [y/N]`,
    notConfirmed: (id) => `nothing was deleted: ${id} is deleted only on the answer y`,
    done: (id) => `deleted the deck ${id} with all its versions, share links and views`,
    notFound: (id) => `${p.appUrl} has no deck ${id} of yours: check the id or the address (only a deck's owner can delete it)`,
    needsYes: 'delete asks before deleting, and it cannot ask here (no terminal, or --json): pass --yes to delete without asking',
    forbidden: (id) =>
      `${p.appUrl} refused to delete ${id} with this token: deleting needs a personal API token from ${p.appUrl}/settings (an OAuth access token is refused)`,
  },
  ja: {
    confirm: (title, id) => `「${title}」(${id}) を、すべての版、共有リンク、閲覧の記録ごと消しますか。元には戻せません。[y/N]`,
    notConfirmed: (id) => `何も消していません。${id} を消すのは y と答えたときだけです`,
    done: (id) => `資料 ${id} を、すべての版、共有リンク、閲覧の記録ごと消しました`,
    notFound: (id) => `${p.appUrl} に、あなたの資料 ${id} はありません。id かアドレスを確かめてください (資料を消せるのは持ち主だけです)`,
    needsYes: 'delete は消す前に確かめますが、ここでは聞けません (端末が無いか、--json です)。確かめずに消すなら --yes を付けてください',
    forbidden: (id) =>
      `${p.appUrl} がこのトークンでの ${id} の削除を断りました。消すには ${p.appUrl}/settings で作る自分の API トークンが要ります (OAuth の access token は断られます)`,
  },
}

// The six English delete messages of cli/src/i18n.ts the Japanese cases
// here make (confirm, not confirmed, done, not found, needs --yes,
// forbidden), whole, with the server's address and the given title and id
// put in: none of them may show in a
// Japanese output. Whole messages, so the deck's title, an id or a JSON
// code in an output cannot match one.
function englishMessages(title: string, id: string): string[] {
  const m = messages.en
  return [m.confirm(title, id), m.notConfirmed(id), m.done(id), m.notFound(id), m.needsYes, m.forbidden(id)]
}

// The delete on a terminal: the question with the deck's title and id, then
// for n the not-confirmed message (exit 1, the deck stays) and for y the done
// message (exit 0, the deck is gone). Returns the two runs and the deck.
async function terminalDelete(t: TestContext, lang: 'en' | 'ja', env: EnvChanges): Promise<{ runs: TerminalRun[]; deck: Published }> {
  const m = messages[lang]
  const owner = await newMember(`cli-tty-${lang}`)
  const deck = publishMarked(owner)
  const args = ['delete', deck.id]
  const question = `slidev-spot: ${m.confirm(deck.title, deck.id)}`

  const no = await cliOnTerminal(owner.token, args, { answer: 'n', env })
  logTerminal(t, 'owner ssp_ token', args, 'n', no)
  const noText = plain(no)
  assert.equal(no.status, 1, noText)
  assert.ok(noText.includes(question), `the question names the deck: ${JSON.stringify(noText)}`)
  const afterNo = noText.slice(noText.lastIndexOf(question) + question.length)
  assert.match(afterNo, new RegExp(`^ n\\n+slidev-spot: ${escaped(m.notConfirmed(deck.id))}\\n$`), `n, then the not-confirmed message: ${JSON.stringify(noText)}`)
  assert.ok(!noText.includes(m.done(deck.id)), noText)
  await assertKept(deck, owner)

  const yes = await cliOnTerminal(owner.token, args, { answer: 'y', env })
  logTerminal(t, 'owner ssp_ token', args, 'y', yes)
  const yesText = plain(yes)
  assert.equal(yes.status, 0, yesText)
  assert.ok(yesText.includes(question), `the question names the deck: ${JSON.stringify(yesText)}`)
  const afterYes = yesText.slice(yesText.lastIndexOf(question) + question.length)
  // stdout has the id, stderr the done message; on the terminal they may
  // come in either order.
  const tail = afterYes.replace(/^ y\n+/, '').split('\n').filter((line) => line !== '').sort()
  assert.deepEqual(tail, [deck.id, `slidev-spot: ${m.done(deck.id)}`].sort(), `y, then the id and the done message: ${JSON.stringify(yesText)}`)
  await assertDeleted(deck, owner)
  return { runs: [no, yes], deck }
}

function escaped(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

test('on a terminal, delete names the deck and asks', async (t) => {
  await terminalDelete(t, 'en', english)
})

test('no terminal and no --yes refuses without asking', async (t) => {
  const owner = await newMember('cli-no-tty')
  const deck = publishMarked(owner)
  for (const json of [false, true]) {
    const args = ['delete', deck.id, ...(json ? ['--json'] : [])]
    const run = cli(owner.token, args, english)
    logRun(t, 'owner ssp_ token', args, run)
    assert.equal(run.status, 2, run.stderr)
    for (const text of [run.stdout, run.stderr]) {
      assert.ok(!text.includes('[y/N]') && !text.includes(deck.title), `nothing was asked: ${JSON.stringify(text)}`)
    }
    if (json) {
      assert.equal(run.stderr, '')
      assert.deepEqual(JSON.parse(run.stdout), { error: { code: 'usage', message: messages.en.needsYes } })
    } else {
      assert.equal(run.stdout, '')
      assert.equal(run.stderr, `slidev-spot: ${messages.en.needsYes}\n`)
    }
  }
  await assertKept(deck, owner)
})

test('Japanese messages: every delete message is in Japanese and in English', async (t) => {
  for (const [lang, env] of [
    ['ja', japanese],
    ['en', english],
  ] as const) {
    const m = messages[lang]
    // Each output, with the title and id of the deck it is about.
    const outputs: { output: string; title: string; id: string }[] = []

    // The question, n and y.
    const onTerminal = await terminalDelete(t, lang, env)
    for (const run of onTerminal.runs) outputs.push({ output: plain(run), title: onTerminal.deck.title, id: onTerminal.deck.id })

    const owner = await newMember(`cli-lang-${lang}`)
    const deck = publishMarked(owner)

    // Not found: a random id with --yes.
    const random = randomId()
    const missing = cli(owner.token, ['delete', random, '--yes'], env)
    logRun(t, `${lang} owner ssp_ token`, ['delete', random, '--yes'], missing)
    assert.equal(missing.status, 1, missing.stderr)
    assert.equal(missing.stdout, '')
    assert.equal(missing.stderr, `slidev-spot: ${m.notFound(random)}\n`)
    outputs.push({ output: missing.stderr, title: deck.title, id: random })

    // No terminal and no --yes.
    const refused = cli(owner.token, ['delete', deck.id], env)
    logRun(t, `${lang} owner ssp_ token`, ['delete', deck.id], refused)
    assert.equal(refused.status, 2, refused.stderr)
    assert.equal(refused.stdout, '')
    assert.equal(refused.stderr, `slidev-spot: ${m.needsYes}\n`)
    outputs.push({ output: refused.stderr, title: deck.title, id: deck.id })

    // An OAuth access token, with --yes: the CLI sends it, and the server's
    // 403 reaches the user in the user's language.
    const oauth = await oauthToken(owner)
    const forbidden = cli(oauth, ['delete', deck.id, '--yes'], env)
    logRun(t, `${lang} owner OAuth token`, ['delete', deck.id, '--yes'], forbidden)
    assert.equal(forbidden.status, 1, forbidden.stderr)
    assert.equal(forbidden.stdout, '')
    assert.equal(forbidden.stderr, `slidev-spot: ${m.forbidden(deck.id)}\n`)
    outputs.push({ output: forbidden.stderr, title: deck.title, id: deck.id })
    await assertKept(deck, owner)

    if (lang === 'ja') {
      for (const { output, title, id } of outputs) {
        for (const english of englishMessages(title, id)) assert.ok(!output.includes(english), `no English message ${JSON.stringify(english)} in ${JSON.stringify(output)}`)
      }
    }
  }
})

interface Counts {
  screen: number
  cli: number
  mcp: number
}

// The admin's delete counts, summed over every week of the usage report.
async function allDeleteCounts(): Promise<Counts> {
  const kpis = await api<{ weeks: { counts: Record<string, Counts | undefined> }[] }>('/api/admin/kpis', admin())
  assert.equal(kpis.status, 200, `GET /api/admin/kpis: ${JSON.stringify(kpis.body)}`)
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

test('delete counting: refused and unanswered deletes count nothing, one delete --yes counts one for the CLI', async (t) => {
  const owner = await newMember('cli-counted')
  const deck = publishMarked(owner)
  const oauth = await oauthToken(owner)
  const before = await allDeleteCounts()
  t.diagnostic(`delete counts before: ${JSON.stringify(before)}`)

  const random = randomId()
  const missing = cli(owner.token, ['delete', random, '--yes'], english)
  assert.equal(missing.status, 1, missing.stderr)
  assert.equal(missing.stderr, `slidev-spot: ${messages.en.notFound(random)}\n`)
  // Sent by the CLI and refused by the server with its 403.
  const forbidden = cli(oauth, ['delete', deck.id, '--yes'], english)
  assert.equal(forbidden.status, 1, forbidden.stderr)
  assert.equal(forbidden.stderr, `slidev-spot: ${messages.en.forbidden(deck.id)}\n`)
  const unasked = cli(owner.token, ['delete', deck.id], english)
  assert.equal(unasked.status, 2, unasked.stderr)
  assert.equal(unasked.stderr, `slidev-spot: ${messages.en.needsYes}\n`)
  const no = await cliOnTerminal(owner.token, ['delete', deck.id], { answer: 'n', env: english })
  assert.equal(no.status, 1, plain(no))
  assert.ok(plain(no).includes(`slidev-spot: ${messages.en.notConfirmed(deck.id)}`), plain(no))
  await assertKept(deck, owner)

  const refused = await allDeleteCounts()
  t.diagnostic(`delete counts after not found, OAuth 403, no terminal and the answer n: ${JSON.stringify(refused)}`)
  assert.deepEqual(refused, before, 'no refused or unanswered delete is counted')

  const done = cli(owner.token, ['delete', deck.id, '--yes'], english)
  assert.equal(done.status, 0, done.stderr)
  assert.equal(done.stderr, `slidev-spot: ${messages.en.done(deck.id)}\n`)
  await assertDeleted(deck, owner)

  const after = await allDeleteCounts()
  t.diagnostic(`delete counts after one delete --yes with an ssp_ token: ${JSON.stringify(after)}`)
  assert.deepEqual(after, { ...before, cli: before.cli + 1 }, 'one delete, counted once for the CLI')
})
