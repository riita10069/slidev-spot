// Helpers the feature tests in suite/ share: unique names, calls to the
// product's API with a token or a session cookie, users and tokens made
// through the API, publishing a deck, the test decks (fixtures/ and the
// committed Slidev builds, such as the sales-pitch deck), the CLI served by
// the product, and polling with a deadline instead of sleeping. The helpers
// that talk to the product are bound to the product of the run; helpersFor
// gives the same ones for another product a test launched itself, or a tool
// such as tools/readme-assets/capture.ts that started its own.
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash, randomBytes } from 'node:crypto'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { BrowserContext, Page } from 'playwright-core'

import { product, type Product, type Running } from './context.ts'
import { onTerminal, type TerminalRun } from './terminal.ts'

// The product of the run, read from the environment run.ts set when it is
// first used, so that a script that only uses helpersFor can import this
// file without that environment.
export const p: Product = new Proxy({} as Product, {
  get: (_, key) => Reflect.get(product(), key),
})

const e2eDir = fileURLToPath(new URL('..', import.meta.url))
const repo = resolve(e2eDir, '../..')

// A name no other test uses: prefix-<8 hex>, valid as a username and a deck
// name.
export function unique(prefix: string): string {
  return `${prefix}-${randomBytes(4).toString('hex')}`
}

export type Auth = { token: string } | { cookie: string } | undefined

export interface Reply<T> {
  status: number
  headers: Headers
  body: T
}

export interface Deck {
  id: string
  name: string
  title: string
  tags: string[]
  url: string
  frameUrl?: string
  updatedAt: string
  snippet?: string
}

export interface User {
  id: number
  username: string
  role: string
  source: string
}

export interface DeckFiles {
  // The directory with slides.md and dist/.
  dir: string
  slides: string
  dist: string
}

function deckFiles(dir: string): DeckFiles {
  return { dir, slides: join(dir, 'slides.md'), dist: join(dir, 'dist') }
}

// A handmade deck under fixtures/: slides.md and dist/index.html.
export function fixture(name: 'onboarding' | 'roadmap' | 'probe'): DeckFiles {
  return deckFiles(join(e2eDir, 'fixtures', name))
}

const slidevDecks = new Map<string, string>()

// One of the real Slidev builds committed in the repository
// (sales-pitch, design-review, team-theme): its base64 gzip tar, found with
// git ls-files and decoded into a new temporary directory (removed when
// the process ends). The committed file is only read.
export function slidevDeck(name: string): DeckFiles {
  let dir = slidevDecks.get(name)
  if (dir === undefined) {
    const files = execFileSync('git', ['ls-files', `*${name}.tgz.b64`], { cwd: repo, encoding: 'utf8' }).split('\n').filter(Boolean)
    const file = files[0]
    if (file === undefined) throw new Error(`git ls-files finds no ${name}.tgz.b64 in the repository`)
    const tmp = mkdtempSync(join(tmpdir(), 'slidev-spot-e2e-deck-'))
    process.on('exit', () => rmSync(tmp, { recursive: true, force: true }))
    execFileSync('tar', ['-xzf', '-', '-C', tmp], { input: Buffer.from(readFileSync(join(repo, file), 'utf8'), 'base64') })
    dir = join(tmp, name)
    slidevDecks.set(name, dir)
  }
  return deckFiles(dir)
}

// The real Slidev build of the sales-pitch deck.
export function salesPitch(): DeckFiles {
  return slidevDeck('sales-pitch')
}

export interface CliRun {
  status: number | null
  stdout: string
  stderr: string
}

// Changes to the environment of a command: a value replaces the variable,
// undefined removes it (LC_ALL: undefined, so that LANG decides the CLI's
// language).
export type EnvChanges = Record<string, string | undefined>

export function withEnv(base: NodeJS.ProcessEnv, changes: EnvChanges = {}): NodeJS.ProcessEnv {
  const env = { ...base }
  for (const [key, value] of Object.entries(changes)) {
    if (value === undefined) delete env[key]
    else env[key] = value
  }
  return env
}

// What a tool call through /mcp answered: the text of the result's content
// joined, and whether the tool reported an error.
export interface ToolAnswer {
  text: string
  isError: boolean
}

export type Member = User & { password: string; cookie: string; token: string }

// The helpers that talk to one product.
export function helpersFor(site: Running) {
  // One request to the app origin. A JSON answer is parsed, anything else
  // is the text. With a cookie it sends the app's Origin, as a browser page
  // of the app does.
  async function api<T = unknown>(
    path: string,
    auth?: Auth,
    init: { method?: string; json?: unknown; body?: RequestInit['body'] } = {},
  ): Promise<Reply<T>> {
    const headers: Record<string, string> = {}
    if (auth !== undefined && 'token' in auth) headers.authorization = `Bearer ${auth.token}`
    if (auth !== undefined && 'cookie' in auth) {
      headers.cookie = auth.cookie
      headers.origin = site.appUrl
    }
    let body = init.body
    if (init.json !== undefined) {
      headers['content-type'] = 'application/json'
      body = JSON.stringify(init.json)
    }
    const res = await fetch(`${site.appUrl}${path}`, { method: init.method ?? 'GET', headers, body })
    const text = await res.text()
    const json = (res.headers.get('content-type') ?? '').includes('application/json')
    return { status: res.status, headers: res.headers, body: (json && text !== '' ? JSON.parse(text) : text) as T }
  }

  let adminToken: string | undefined

  // An API token of the admin the product started with, made once per
  // suite file with `slidev-spot token create`.
  function admin(): { token: string } {
    adminToken ??= site.createToken({ user: site.admin.username, name: unique('e2e-admin'), account: 'local' })
    return { token: adminToken }
  }

  // A new local user (role user) made by the admin through the API.
  async function newUser(prefix = 'user'): Promise<User & { password: string }> {
    const username = unique(prefix)
    const password = `pw-${randomBytes(9).toString('base64url')}`
    const res = await api<User>('/api/admin/users', admin(), { method: 'POST', json: { username, password, role: 'user' } })
    if (res.status !== 201) throw new Error(`POST /api/admin/users answered ${res.status}: ${JSON.stringify(res.body)}`)
    return { ...res.body, password }
  }

  // Signs in with POST /api/session and returns the session cookie as
  // name=value.
  async function signIn(username: string, password: string): Promise<string> {
    const res = await fetch(`${site.appUrl}/api/session`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ username, password }),
    })
    await res.body?.cancel()
    if (res.status !== 204) throw new Error(`POST /api/session for ${username} answered ${res.status}`)
    const cookie = res.headers.getSetCookie().find((c) => c.startsWith('slidev_spot_session='))
    if (cookie === undefined) throw new Error('POST /api/session set no session cookie')
    return cookie.split(';')[0] ?? ''
  }

  // Signs the browser context in with POST /api/session from the context
  // itself, so it holds the session cookie exactly as the product set it
  // (HttpOnly, SameSite), as a person's browser does after signing in.
  async function signInBrowser(context: BrowserContext, username: string, password: string): Promise<void> {
    const res = await context.request.post(`${site.appUrl}/api/session`, {
      data: { username, password },
      headers: { origin: site.appUrl },
    })
    if (res.status() !== 204) throw new Error(`POST /api/session for ${username} from the browser answered ${res.status()}`)
  }

  // A new personal API token of the signed-in user, through POST /api/tokens.
  async function newToken(cookie: string, name = unique('token')): Promise<{ id: number; name: string; token: string }> {
    const res = await api<{ id: number; name: string; token: string }>('/api/tokens', { cookie }, { method: 'POST', json: { name } })
    if (res.status !== 201) throw new Error(`POST /api/tokens answered ${res.status}: ${JSON.stringify(res.body)}`)
    return res.body
  }

  // A token of the signed-in user that was revoked with DELETE /api/tokens/{id}.
  async function revokedToken(cookie: string): Promise<string> {
    const made = await newToken(cookie)
    const res = await api(`/api/tokens/${made.id}`, { cookie }, { method: 'DELETE' })
    if (res.status !== 204) throw new Error(`DELETE /api/tokens/${made.id} answered ${res.status}`)
    return made.token
  }

  // A new user, signed in, with an API token.
  async function newMember(prefix = 'member'): Promise<Member> {
    const user = await newUser(prefix)
    const cookie = await signIn(user.username, user.password)
    const { token } = await newToken(cookie)
    return { ...user, cookie, token }
  }

  // Publishes files as name with POST /api/decks, as the CLI does: the
  // name, slides.md and a gzip tar of dist/.
  async function publish(auth: Auth, name: string, files: DeckFiles): Promise<Reply<Deck>> {
    const tar = execFileSync('tar', ['-czf', '-', '-C', files.dist, '.'], { maxBuffer: 256 * 1024 * 1024 })
    const form = new FormData()
    form.append('name', name)
    form.append('slides', new Blob([readFileSync(files.slides)], { type: 'text/markdown' }), 'slides.md')
    form.append('dist', new Blob([tar], { type: 'application/gzip' }), 'dist.tgz')
    return api<Deck>('/api/decks', auth, { method: 'POST', body: form })
  }

  // Runs the CLI the product serves, as the README tells agents to:
  // npx <app>/cli/slidev-spot.tgz <args>, with SLIDEV_SPOT_URL and
  // SLIDEV_SPOT_TOKEN, then env's changes. Its stdin, stdout and stderr are
  // pipes, so it is not on a terminal.
  function cli(token: string, args: string[], env: EnvChanges = {}): CliRun {
    const run = spawnSync('npx', ['--yes', `${site.appUrl}/cli/slidev-spot.tgz`, ...args], {
      cwd: tmpdir(),
      encoding: 'utf8',
      env: withEnv(cliEnv(token), env),
      timeout: 120_000,
    })
    if (run.error !== undefined) throw run.error
    return { status: run.status, stdout: run.stdout, stderr: run.stderr }
  }

  function cliEnv(token: string): NodeJS.ProcessEnv {
    return { ...process.env, SLIDEV_SPOT_URL: site.appUrl, SLIDEV_SPOT_TOKEN: token, NO_UPDATE_NOTIFIER: '1' }
  }

  // Runs the same CLI as cli, on a pseudo-terminal (see terminal.ts): once
  // the output shows the question's [y/N], answer is typed with a newline.
  // With no answer, or when no question shows within questionTimeoutMs,
  // input is closed and the CLI is left to end, so a check can see that
  // nothing was asked. npm is kept quiet so that only the CLI's output is
  // on the terminal.
  function cliOnTerminal(
    token: string,
    args: string[],
    options: { answer?: string; env?: EnvChanges; questionTimeoutMs?: number } = {},
  ): Promise<TerminalRun> {
    const npm = { npm_config_progress: 'false', npm_config_loglevel: 'error', npm_config_update_notifier: 'false', npm_config_fund: 'false' }
    return onTerminal('npx', ['--yes', `${site.appUrl}/cli/slidev-spot.tgz`, ...args], {
      cwd: tmpdir(),
      env: withEnv(cliEnv(token), { ...npm, ...options.env }),
      answer: options.answer,
      questionTimeoutMs: options.questionTimeoutMs,
    })
  }

  // An OAuth access token of the member, got through the product's own
  // OAuth as an MCP client gets one: a public client registered from the
  // metadata, PKCE S256, scope decks and no resource, so the token is good
  // for /mcp and /api. The member's session cookie opens the consent page,
  // the consent form is approved with the app's Origin, and the redirects
  // are followed by hand to the callback's code.
  async function oauthToken(member: { cookie: string }): Promise<string> {
    const meta = (await (await fetch(`${site.appUrl}/.well-known/oauth-authorization-server`)).json()) as Record<string, string>
    const redirect = 'http://127.0.0.1:9/callback'
    const reg = await fetch(meta.registration_endpoint ?? '', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ client_name: unique('e2e-mcp'), redirect_uris: [redirect], grant_types: ['authorization_code'], token_endpoint_auth_method: 'none' }),
    })
    if (reg.status !== 201) throw new Error(`client registration answered ${reg.status}: ${await reg.text()}`)
    const client = (await reg.json()) as { client_id: string }
    const verifier = randomBytes(32).toString('base64url')
    const state = randomBytes(8).toString('hex')
    const start = new URL(meta.authorization_endpoint ?? '')
    const params = {
      response_type: 'code',
      client_id: client.client_id,
      redirect_uri: redirect,
      code_challenge: createHash('sha256').update(verifier).digest('base64url'),
      code_challenge_method: 'S256',
      state,
      scope: 'decks',
    }
    for (const [k, v] of Object.entries(params)) start.searchParams.set(k, v)
    const consent = await fetch(start, { headers: { cookie: member.cookie }, redirect: 'manual' })
    const page = await consent.text()
    const action = /<form method="post" action="([^"]+)">/.exec(page)?.[1]
    const request = /<input type="hidden" name="request" value="([^"]+)">/.exec(page)?.[1]
    if (consent.status !== 200 || action === undefined || request === undefined) {
      throw new Error(`the consent page answered ${consent.status} ${consent.headers.get('location') ?? ''} without the consent form`)
    }
    const decided = await fetch(new URL(action, site.appUrl), {
      method: 'POST',
      headers: { cookie: member.cookie, origin: site.appUrl, 'content-type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({ request, decision: 'approve' }),
      redirect: 'manual',
    })
    await decided.body?.cancel()
    // The decision goes to /oauth/authorize/continue, which goes to the
    // client's redirect URI with the code.
    let to = decided.headers.get('location') ?? ''
    for (let hops = 0; !to.startsWith(`${redirect}?`); hops++) {
      if (to === '' || hops === 5) throw new Error(`the consent did not lead to ${redirect} (last ${decided.status} ${to})`)
      const next = await fetch(new URL(to, site.appUrl), { headers: { cookie: member.cookie }, redirect: 'manual' })
      await next.body?.cancel()
      to = next.headers.get('location') ?? ''
    }
    const back = new URL(to)
    const code = back.searchParams.get('code')
    if (code === null || back.searchParams.get('state') !== state) throw new Error(`the callback has no code or another state: ${back.search.replace(/code=[^&]*/, 'code=…')}`)
    const res = await fetch(meta.token_endpoint ?? '', {
      method: 'POST',
      headers: { 'content-type': 'application/x-www-form-urlencoded' },
      body: new URLSearchParams({ grant_type: 'authorization_code', code, redirect_uri: redirect, client_id: client.client_id, code_verifier: verifier }),
    })
    const issued = (await res.json()) as { access_token?: string; error?: string }
    if (res.status !== 200 || issued.access_token === undefined) throw new Error(`the code exchange answered ${res.status} ${issued.error ?? ''}`)
    return issued.access_token
  }

  // Calls the tool with args on <app>/mcp as an MCP client does over
  // Streamable HTTP: initialize, notifications/initialized, then
  // tools/call, with the OAuth access token (personal ssp_ tokens are
  // refused there). An answer may be JSON or text/event-stream.
  async function mcp(token: string, tool: string, args: Record<string, unknown> = {}): Promise<ToolAnswer> {
    let id = 0
    let session: string | undefined
    async function send(method: string, params: unknown, notification = false): Promise<unknown> {
      const headers: Record<string, string> = {
        authorization: `Bearer ${token}`,
        'content-type': 'application/json',
        accept: 'application/json, text/event-stream',
        'mcp-protocol-version': '2025-06-18',
      }
      if (session !== undefined) headers['mcp-session-id'] = session
      const message = notification ? { jsonrpc: '2.0', method, params } : { jsonrpc: '2.0', id: ++id, method, params }
      const res = await fetch(`${site.appUrl}/mcp`, { method: 'POST', headers, body: JSON.stringify(message) })
      session = res.headers.get('mcp-session-id') ?? session
      const text = await res.text()
      if (notification) {
        if (res.status !== 202 && res.status !== 200) throw new Error(`MCP ${method} answered ${res.status}: ${text}`)
        return undefined
      }
      if (res.status !== 200) throw new Error(`MCP ${method} answered ${res.status}: ${text}`)
      const body = (res.headers.get('content-type') ?? '').includes('text/event-stream') ? eventData(text) : text
      const reply = JSON.parse(body) as { result?: unknown; error?: { message: string } }
      if (reply.error !== undefined) throw new Error(`MCP ${method} failed: ${reply.error.message}`)
      return reply.result
    }
    await send('initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'slidev-spot-e2e', version: '0' } })
    await send('notifications/initialized', {}, true)
    const result = (await send('tools/call', { name: tool, arguments: args })) as { content?: { type: string; text?: string }[]; isError?: boolean }
    return { text: (result.content ?? []).map((c) => c.text ?? '').join('\n'), isError: result.isError === true }
  }

  // The data of the first event of a text/event-stream answer that has any:
  // the JSON-RPC reply.
  function eventData(stream: string): string {
    for (const event of stream.split(/\r?\n\r?\n/)) {
      const data = event
        .split(/\r?\n/)
        .filter((line) => line.startsWith('data:'))
        .map((line) => line.slice(5).replace(/^ /, ''))
      if (data.length > 0) return data.join('\n')
    }
    throw new Error(`the event stream has no data: ${stream}`)
  }

  // Signs in on the sign-in screen the page is on (or goes to it).
  async function signInWithForm(page: Page, username: string, password: string): Promise<void> {
    if (new URL(page.url()).pathname !== '/signin') await page.goto(`${site.appUrl}/signin`)
    await page.getByLabel('Username').fill(username)
    await page.getByLabel('Password').fill(password)
    await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  }

  // Calls fn with a directory holding the product's DATA_DIR as it is now:
  // the DATA_DIR itself with the binary, a copy of the container's /data
  // (docker cp, removed afterwards) with the image. fn only reads it.
  function readData<T>(fn: (dir: string) => T): T {
    if (site.target === 'binary') return fn(site.dataDir ?? '')
    const tmp = mkdtempSync(join(tmpdir(), 'slidev-spot-e2e-data-'))
    try {
      execFileSync('docker', ['cp', `${site.container ?? ''}:/data/.`, tmp], { stdio: ['ignore', 'ignore', 'pipe'] })
      return fn(tmp)
    } finally {
      rmSync(tmp, { recursive: true, force: true })
    }
  }

  return {
    api,
    admin,
    newUser,
    signIn,
    signInBrowser,
    newToken,
    revokedToken,
    newMember,
    publish,
    cli,
    cliOnTerminal,
    oauthToken,
    mcp,
    signInWithForm,
    readData,
  }
}

export const {
  api,
  admin,
  newUser,
  signIn,
  signInBrowser,
  newToken,
  revokedToken,
  newMember,
  publish,
  cli,
  cliOnTerminal,
  oauthToken,
  mcp,
  signInWithForm,
  readData,
} = helpersFor(p)

// Calls fn until it returns something other than undefined, every 100 ms,
// and fails after timeoutMs.
export async function eventually<T>(what: string, fn: () => Promise<T | undefined>, timeoutMs = 10_000): Promise<T> {
  const deadline = performance.now() + timeoutMs
  for (;;) {
    const got = await fn()
    if (got !== undefined) return got
    if (performance.now() > deadline) throw new Error(`${what}: not within ${timeoutMs / 1000} s`)
    await new Promise((r) => setTimeout(r, 100))
  }
}
