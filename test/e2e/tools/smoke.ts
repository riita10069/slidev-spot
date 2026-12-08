// A smoke check of a running slidev-spot, from the outside, the way a user
// and the CLI reach it: the app serves the UI, the admin signs in and
// creates a token, the token lists decks and publishes the onboarding
// fixture (test/e2e/fixtures/onboarding), and the deck opens on the decks
// origin. Everything it made is deleted again. Run by node with type
// stripping, without dependencies:
//
//   ADMIN_PASSWORD=... node smoke.ts <app-url> <decks-url>
//
// <app-url> is the server's PUBLIC_URL origin (the cookie writes send it as
// Origin), <decks-url> its DECKS_URL origin. The admin is ADMIN_USERNAME
// (default admin) with ADMIN_PASSWORD, read from the environment only. It
// prints one `smoke: ok ...` line per step on stdout and exits 0; on the
// first failure one `smoke: <step>: <reason>` line on stderr and exit 1; on
// a usage error exit 2. No line holds the password, the cookie, the token
// or a grant.
import { randomBytes } from 'node:crypto'
import { readdirSync, readFileSync, realpathSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { gzipSync } from 'node:zlib'

export type Fetch = (input: URL, init: RequestInit) => Promise<Response>

export interface SmokeOptions {
  app: string
  decks: string
  username: string
  password: string
  fetch: Fetch
  // Called with each `smoke: ok ...` line.
  log: (line: string) => void
  timeoutMs?: number
}

// The words of the fixture's dist/index.html the deck origin must serve.
export const fixtureText = 'Welcome aboard'
export const fixtureDir = fileURLToPath(new URL('../fixtures/onboarding/', import.meta.url))

// A failed step; its message is the reason, safe to print.
export class SmokeError extends Error {
  step: string
  constructor(step: string, reason: string) {
    super(reason)
    this.step = step
  }
}

// What a failed fetch says about the network, without its message: that may
// hold the URL or a header. Only an error code such as ECONNREFUSED is kept,
// as cli/src/api.ts does.
export function networkReason(err: unknown): string {
  if ((err as { name?: unknown } | null)?.name === 'TimeoutError') return 'timed out'
  const cause = (err as { cause?: unknown } | null)?.cause
  const nested = (cause as { errors?: unknown[] } | null)?.errors?.[0]
  for (const e of [cause, nested, err]) {
    const code = (e as { code?: unknown } | null)?.code
    if (typeof code === 'string' && /^[A-Z][A-Z0-9_]{0,63}$/.test(code)) return code
  }
  return 'fetch failed'
}

// The code of a slidev-spot error body, {"error":{"code":...}}, or "".
function errorCode(body: unknown): string {
  const code = (body as { error?: { code?: unknown } } | null)?.error?.code
  return typeof code === 'string' && /^[a-z][a-z0-9_]{0,63}$/.test(code) ? ` ${code}` : ''
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

// A gzip tar of the regular files under dir (ustar headers only, names
// relative to dir), as the CLI uploads a dist.
export function tarGz(dir: string): Buffer {
  const blocks: Buffer[] = []
  const walk = (rel: string) => {
    for (const e of readdirSync(join(dir, rel), { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
      const name = rel === '' ? e.name : `${rel}/${e.name}`
      if (e.isDirectory()) {
        walk(name)
        continue
      }
      if (!e.isFile()) continue
      const data = readFileSync(join(dir, name))
      if (Buffer.byteLength(name) > 100) throw new Error(`${name}: the name is too long for a ustar header`)
      blocks.push(header(name, data.length), data, Buffer.alloc((512 - (data.length % 512)) % 512))
    }
  }
  walk('')
  blocks.push(Buffer.alloc(1024))
  return gzipSync(Buffer.concat(blocks))
}

function header(name: string, size: number): Buffer {
  const b = Buffer.alloc(512)
  const octal = (value: number, width: number) => value.toString(8).padStart(width - 1, '0') + '\0'
  b.write(name, 0, 100, 'utf8')
  b.write(octal(0o644, 8), 100, 'ascii')
  b.write(octal(0, 8), 108, 'ascii') // uid
  b.write(octal(0, 8), 116, 'ascii') // gid
  b.write(octal(size, 12), 124, 'ascii')
  b.write(octal(0, 12), 136, 'ascii') // mtime
  b.write(' '.repeat(8), 148, 'ascii') // the checksum counts as spaces
  b.write('0', 156, 'ascii') // a regular file
  b.write('ustar\0', 257, 'ascii')
  b.write('00', 263, 'ascii')
  let sum = 0
  for (const byte of b) sum += byte
  b.write(sum.toString(8).padStart(6, '0') + '\0 ', 148, 'ascii')
  return b
}

interface Answer {
  // The method and the path (a request to the app's /api) or the URL, never
  // with the query.
  label: string
  status: number
  type: string
  text: string
  body: unknown
  cookies: string[]
  location: string
}

type Init = { headers?: Record<string, string>; body?: BodyInit }

// The failure of a step on answer a: its status and error code, and what
// else was wrong when want is given.
function refused(step: string, a: Answer, want?: string): SmokeError {
  return new SmokeError(step, `${a.label} answered ${a.status}${errorCode(a.body)}${want === undefined ? '' : ` ${want}`}`)
}

// origin returns the origin of an http(s) URL that is nothing but one (a
// trailing / allowed), else undefined.
export function originOf(raw: string): string | undefined {
  let u: URL
  try {
    u = new URL(raw)
  } catch {
    return undefined
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return undefined
  if (u.username !== '' || u.password !== '' || u.pathname !== '/' || u.search !== '' || u.hash !== '') return undefined
  if (!raw.endsWith('/') && raw !== u.origin) return undefined
  return u.origin
}

export async function smoke(o: SmokeOptions): Promise<void> {
  const app = originOf(o.app)
  const decks = originOf(o.decks)
  if (app === undefined || decks === undefined) throw new Error('smoke: the app and decks URLs must be http(s) origins')
  const timeoutMs = o.timeoutMs ?? 15_000
  const suffix = randomBytes(4).toString('hex')

  // One request, answered with status (or one of them): else the step fails.
  const expect = async (step: string, method: string, url: URL, init: Init, status: number | number[]): Promise<Answer> => {
    const label = `${method} ${url.origin === app && url.pathname.startsWith('/api/') ? url.pathname : url.origin + url.pathname}`
    let res: Response
    let text: string
    try {
      res = await o.fetch(url, {
        method,
        headers: init.headers,
        body: init.body,
        // A redirect would carry the cookie or token elsewhere; it is an
        // unexpected answer instead.
        redirect: 'manual',
        signal: AbortSignal.timeout(timeoutMs),
      })
      text = await res.text()
    } catch (err) {
      throw new SmokeError(step, `${label} failed: ${networkReason(err)}`)
    }
    let body: unknown
    try {
      body = JSON.parse(text)
    } catch {
      body = undefined
    }
    const a = {
      label,
      status: res.status,
      type: res.headers.get('content-type') ?? '',
      text,
      body,
      cookies: res.headers.getSetCookie(),
      location: res.headers.get('location') ?? '',
    }
    if (!(Array.isArray(status) ? status : [status]).includes(a.status)) throw refused(step, a)
    return a
  }
  const api = (path: string) => new URL(path, app)

  let cookie: string | undefined
  let token: string | undefined
  let tokenId: number | undefined
  let deckId: string | undefined
  const cookieHeaders = () => ({ Cookie: cookie ?? '', Origin: app })
  const bearer = () => ({ Authorization: `Bearer ${token ?? ''}`, Accept: 'application/json' })
  let failed = false
  try {
    {
      const step = 'app'
      let a = await expect(step, 'GET', new URL('/', app), { headers: { Accept: 'text/html' } }, [200, 302])
      let via = ''
      if (a.status === 302) {
        // Signed out, / sends a browser to the sign-in page, which the UI
        // serves too. Followed once, on the app's origin only.
        let to: URL | undefined
        try {
          to = a.location === '' ? undefined : new URL(a.location, app)
        } catch {
          to = undefined
        }
        if (to === undefined || to.origin !== app) throw refused(step, a, 'without a Location on the app\'s origin')
        a = await expect(step, 'GET', to, { headers: { Accept: 'text/html' } }, 200)
        via = ` via ${to.pathname}`
      }
      if (!a.type.startsWith('text/html')) throw refused(step, a, 'not as text/html')
      if (!a.text.includes('<div id="app">')) throw refused(step, a, 'without the UI\'s <div id="app">')
      o.log(`smoke: ok app: GET ${app}/ serves the UI${via}`)
    }
    {
      const step = 'sign-in as admin'
      const a = await expect(step, 'POST', api('/api/session'), {
        headers: { 'Content-Type': 'application/json', Origin: app },
        body: JSON.stringify({ username: o.username, password: o.password }),
      }, 204)
      const pairs = a.cookies.map((c) => c.split(';')[0]?.trim() ?? '').filter((c) => c.includes('='))
      if (pairs.length === 0) throw refused(step, a, 'without a session cookie')
      cookie = pairs.join('; ')
      o.log(`smoke: ok sign-in as admin: POST /api/session as ${o.username}`)
    }
    {
      const step = 'create a token'
      const a = await expect(step, 'POST', api('/api/tokens'), {
        headers: { ...cookieHeaders(), 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: `smoke-${suffix}` }),
      }, 201)
      // The id first, so that the clean-up revokes the token whatever else
      // the answer lacks.
      const id = isRecord(a.body) ? a.body.id : undefined
      if (typeof id === 'number' && Number.isSafeInteger(id)) tokenId = id
      if (!isRecord(a.body) || typeof a.body.token !== 'string' || tokenId === undefined) throw refused(step, a, 'without a token and its id')
      token = a.body.token
      o.log(`smoke: ok create a token: POST /api/tokens made token ${tokenId}`)
    }
    {
      const step = 'list decks'
      const a = await expect(step, 'GET', api('/api/decks'), { headers: bearer() }, 200)
      if (!isRecord(a.body) || !Array.isArray(a.body.decks)) throw refused(step, a, 'without a decks array')
      o.log(`smoke: ok list decks: GET /api/decks with the token lists ${a.body.decks.length}`)
    }
    {
      const step = 'publish'
      const form = new FormData()
      form.set('name', `smoke-${suffix}`)
      form.set('slides', new Blob([new Uint8Array(readFileSync(join(fixtureDir, 'slides.md')))]), 'slides.md')
      form.set('dist', new Blob([new Uint8Array(tarGz(join(fixtureDir, 'dist')))], { type: 'application/gzip' }), 'dist.tgz')
      const a = await expect(step, 'POST', api('/api/decks'), { headers: bearer(), body: form }, 201)
      // The id first, so that the clean-up deletes the deck whatever else
      // the answer lacks.
      const id = isRecord(a.body) ? a.body.id : undefined
      if (typeof id === 'string' && /^[0-9a-f]{1,64}$/.test(id)) deckId = id
      if (!isRecord(a.body) || deckId === undefined || typeof a.body.version !== 'number') throw refused(step, a, 'without an id and a version')
      o.log(`smoke: ok publish: POST /api/decks made deck ${deckId} version ${a.body.version}`)
    }
    let frame: URL
    {
      const step = 'read the deck'
      const a = await expect(step, 'GET', api(`/api/decks/${deckId}`), { headers: bearer() }, 200)
      const raw = isRecord(a.body) ? a.body.frameUrl : undefined
      let parsed: URL | undefined
      try {
        parsed = typeof raw === 'string' ? new URL(raw) : undefined
      } catch {
        parsed = undefined
      }
      if (parsed === undefined) throw refused(step, a, 'without a frameUrl')
      frame = parsed
      o.log(`smoke: ok read the deck: GET /api/decks/${deckId} gives a frameUrl`)
    }
    {
      const step = 'deck origin'
      // The decks origin of the argument, not frameUrl's: a wrong decks URL
      // fails here. Set field by field, so that no path (such as
      // //host/x) can move the grant to another origin.
      const url = new URL(decks)
      url.pathname = frame.pathname
      url.search = frame.search
      const a = await expect(step, 'GET', url, { headers: { Accept: 'text/html' } }, 200)
      if (!a.type.startsWith('text/html')) throw refused(step, a, 'not as text/html')
      if (!a.text.includes(fixtureText)) throw refused(step, a, `without the fixture's "${fixtureText}"`)
      o.log(`smoke: ok deck origin: GET ${decks}${frame.pathname} serves the deck`)
    }
  } catch (err) {
    failed = true
    throw err
  } finally {
    // Every step of the clean-up is tried; after a failed check its own
    // failures are not reported, after passed checks the first one is.
    const step = 'clean up'
    let first: SmokeError | undefined
    const attempt = async (method: string, url: URL, headers: Record<string, string>) => {
      try {
        await expect(step, method, url, { headers }, 204)
      } catch (err) {
        first ??= err instanceof SmokeError ? err : new SmokeError(step, `${method} ${url.pathname} failed`)
      }
    }
    if (deckId !== undefined) await attempt('DELETE', api(`/api/decks/${deckId}`), bearer())
    if (tokenId !== undefined) await attempt('DELETE', api(`/api/tokens/${tokenId}`), cookieHeaders())
    if (cookie !== undefined) await attempt('DELETE', api('/api/session'), cookieHeaders())
    if (!failed) {
      if (first !== undefined) throw first
      o.log('smoke: ok clean up: deleted the deck, the token and the session')
    }
  }
}

export interface MainIO {
  argv: string[]
  env: Record<string, string | undefined>
  fetch: Fetch
  stdout: (line: string) => void
  stderr: (line: string) => void
  timeoutMs?: number
}

const usage = 'smoke: usage: ADMIN_PASSWORD=... node test/e2e/tools/smoke.ts <app-url> <decks-url> (both http(s) origins)'

// main runs the check for the command line argv (without node and the
// script) and returns the exit status.
export async function main(io: MainIO): Promise<number> {
  const [app, decks, ...rest] = io.argv
  if (app === undefined || decks === undefined || rest.length > 0 || originOf(app) === undefined || originOf(decks) === undefined) {
    io.stderr(usage)
    return 2
  }
  const password = io.env.ADMIN_PASSWORD
  if (password === undefined || password === '') {
    io.stderr('smoke: ADMIN_PASSWORD is not set: give the admin password in the environment')
    return 2
  }
  const username = io.env.ADMIN_USERNAME || 'admin'
  try {
    await smoke({ app, decks, username, password, fetch: io.fetch, log: io.stdout, timeoutMs: io.timeoutMs })
    return 0
  } catch (err) {
    io.stderr(err instanceof SmokeError ? `smoke: ${err.step}: ${err.message}` : `smoke: ${err instanceof Error ? err.message : String(err)}`)
    return 1
  }
}

if (process.argv[1] !== undefined && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  process.exitCode = await main({
    argv: process.argv.slice(2),
    env: process.env,
    fetch: (input, init) => fetch(input, init),
    stdout: (line) => process.stdout.write(`${line}\n`),
    stderr: (line) => process.stderr.write(`${line}\n`),
  })
}
