// The OpenID Connect provider of the end-to-end tests: a stdlib-only server
// that slidev-spot's SSO signs in through. It answers discovery, authorize,
// token and jwks, signs ID tokens with an RS256 key generated at start, and
// knows the users below, who are in two groups.
//
// authorize accepts login_hint (a user's sub or username), so a test can sign
// in over plain HTTP; without it, it shows a page with one "Sign in as <name>"
// button per user. token checks the client (Basic or form), the redirect URI
// and the PKCE S256 verifier, and a code works once.
import { createHash, generateKeyPairSync, randomBytes, sign as rsaSign } from 'node:crypto'
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http'
import type { AddressInfo } from 'node:net'

export interface IdpUser {
  sub: string
  username: string
  name: string
  email: string
  groups: string[]
}

export const groups = ['sales', 'engineering'] as const

export const users: readonly IdpUser[] = [
  { sub: 'idp-aiko', username: 'aiko', name: 'Aiko', email: 'aiko@example.test', groups: ['sales'] },
  { sub: 'idp-ben', username: 'ben', name: 'Ben', email: 'ben@example.test', groups: ['engineering'] },
  { sub: 'idp-chika', username: 'chika', name: 'Chika', email: 'chika@example.test', groups: ['sales', 'engineering'] },
]

export interface IdpOptions {
  // Address to listen on: 127.0.0.1, or 0.0.0.0 when a container must reach it.
  listen: string
  // Host in the issuer URL: the address the browser and the product both use.
  host: string
  port?: number
  clientId?: string
  clientSecret?: string
}

export interface Idp {
  issuer: string
  clientId: string
  clientSecret: string
  users: readonly IdpUser[]
  close(): Promise<void>
}

interface Grant {
  user: IdpUser
  clientId: string
  redirectUri: string
  challenge: string
  nonce: string | null
  expires: number
}

const codeLifetimeMs = 60_000
const tokenLifetimeS = 600

const b64 = (v: string | object) => Buffer.from(typeof v === 'string' ? v : JSON.stringify(v)).toString('base64url')

const escapeHtml = (s: string) =>
  s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c] ?? c)

function json(res: ServerResponse, status: number, body: object, headers: Record<string, string> = {}) {
  res.writeHead(status, { 'content-type': 'application/json', 'cache-control': 'no-store', ...headers })
  res.end(JSON.stringify(body))
}

function readBody(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    let body = ''
    req.setEncoding('utf8')
    req.on('data', (c: string) => {
      body += c
      if (body.length > 64 * 1024) req.destroy(new Error('body too large'))
    })
    req.on('end', () => resolve(body))
    req.on('error', reject)
  })
}

// The client's credentials, from Basic (both parts form-encoded, RFC 6749
// 2.3.1) or from the form.
function clientOf(req: IncomingMessage, form: URLSearchParams): { id: string; secret: string } | null {
  const auth = req.headers.authorization ?? ''
  if (auth.startsWith('Basic ')) {
    const raw = Buffer.from(auth.slice(6), 'base64').toString('utf8')
    const i = raw.indexOf(':')
    if (i < 0) return null
    try {
      return {
        id: decodeURIComponent(raw.slice(0, i).replace(/\+/g, ' ')),
        secret: decodeURIComponent(raw.slice(i + 1).replace(/\+/g, ' ')),
      }
    } catch {
      return null
    }
  }
  const id = form.get('client_id')
  const secret = form.get('client_secret')
  return id === null || secret === null ? null : { id, secret }
}

export async function startIdp(opts: IdpOptions): Promise<Idp> {
  const clientId = opts.clientId ?? 'slidev-spot-e2e'
  const clientSecret = opts.clientSecret ?? randomBytes(18).toString('base64url')
  const { privateKey, publicKey } = generateKeyPairSync('rsa', { modulusLength: 2048 })
  const kid = randomBytes(6).toString('hex')
  const jwk = { ...publicKey.export({ format: 'jwk' }), kid, alg: 'RS256', use: 'sig' }
  const codes = new Map<string, Grant>()
  let issuer = ''

  const signJwt = (claims: object) => {
    const input = `${b64({ alg: 'RS256', typ: 'JWT', kid })}.${b64(claims)}`
    return `${input}.${rsaSign('RSA-SHA256', Buffer.from(input), privateKey).toString('base64url')}`
  }

  const authorize = (url: URL, res: ServerResponse) => {
    const q = url.searchParams
    const redirectUri = q.get('redirect_uri')
    if (q.get('client_id') !== clientId) return json(res, 400, { error: 'unauthorized_client' })
    let back: URL
    try {
      back = new URL(redirectUri ?? '')
    } catch {
      return json(res, 400, { error: 'invalid_request', error_description: 'redirect_uri' })
    }
    const challenge = q.get('code_challenge')
    if (q.get('response_type') !== 'code' || q.get('code_challenge_method') !== 'S256' || !challenge) {
      return json(res, 400, { error: 'invalid_request', error_description: 'code flow with PKCE S256 only' })
    }
    const hint = q.get('login_hint') ?? q.get('user')
    if (hint === null) {
      const keep = [...q].map(([k, v]) => `<input type="hidden" name="${escapeHtml(k)}" value="${escapeHtml(v)}">`).join('')
      const buttons = users
        .map((u) => `<p><button type="submit" name="user" value="${escapeHtml(u.sub)}">Sign in as ${escapeHtml(u.name)}</button></p>`)
        .join('')
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' })
      res.end(`<!doctype html><html lang="en"><title>Test IdP</title><h1>Test IdP</h1><form action="/authorize">${keep}${buttons}</form></html>`)
      return
    }
    const user = users.find((u) => u.sub === hint || u.username === hint || u.email === hint)
    if (user === undefined) return json(res, 400, { error: 'unknown_user' })
    const code = randomBytes(18).toString('base64url')
    codes.set(code, {
      user,
      clientId,
      redirectUri: back.href,
      challenge,
      nonce: q.get('nonce'),
      expires: Date.now() + codeLifetimeMs,
    })
    back.searchParams.set('code', code)
    const state = q.get('state')
    if (state !== null) back.searchParams.set('state', state)
    res.writeHead(302, { location: back.href, 'cache-control': 'no-store' }).end()
  }

  const token = async (req: IncomingMessage, res: ServerResponse) => {
    const form = new URLSearchParams(await readBody(req))
    const client = clientOf(req, form)
    if (client === null || client.id !== clientId || client.secret !== clientSecret) {
      return json(res, 401, { error: 'invalid_client' }, { 'www-authenticate': 'Basic realm="test-idp"' })
    }
    if (form.get('grant_type') !== 'authorization_code') return json(res, 400, { error: 'unsupported_grant_type' })
    const code = form.get('code') ?? ''
    const grant = codes.get(code)
    codes.delete(code)
    const verifier = form.get('code_verifier')
    if (
      grant === undefined ||
      grant.expires < Date.now() ||
      grant.clientId !== client.id ||
      form.get('redirect_uri') !== grant.redirectUri ||
      verifier === null ||
      createHash('sha256').update(verifier).digest('base64url') !== grant.challenge
    ) {
      return json(res, 400, { error: 'invalid_grant' })
    }
    const now = Math.floor(Date.now() / 1000)
    const { user } = grant
    const claims = {
      iss: issuer,
      sub: user.sub,
      aud: clientId,
      iat: now,
      exp: now + tokenLifetimeS,
      preferred_username: user.username,
      name: user.name,
      email: user.email,
      groups: user.groups,
      ...(grant.nonce === null ? {} : { nonce: grant.nonce }),
    }
    json(res, 200, {
      access_token: randomBytes(18).toString('base64url'),
      token_type: 'Bearer',
      expires_in: tokenLifetimeS,
      id_token: signJwt(claims),
    })
  }

  const server = createServer((req, res) => {
    const url = new URL(req.url ?? '/', 'http://idp.invalid')
    switch (url.pathname) {
      case '/healthz':
        return res.end('ok')
      case '/.well-known/openid-configuration':
        return json(res, 200, {
          issuer,
          authorization_endpoint: `${issuer}/authorize`,
          token_endpoint: `${issuer}/token`,
          jwks_uri: `${issuer}/jwks`,
          response_types_supported: ['code'],
          subject_types_supported: ['public'],
          id_token_signing_alg_values_supported: ['RS256'],
          scopes_supported: ['openid', 'profile', 'email', 'groups'],
          token_endpoint_auth_methods_supported: ['client_secret_basic', 'client_secret_post'],
          code_challenge_methods_supported: ['S256'],
          grant_types_supported: ['authorization_code'],
        })
      case '/jwks':
        return json(res, 200, { keys: [jwk] })
      case '/authorize':
        return authorize(url, res)
      case '/token':
        if (req.method !== 'POST') return json(res, 405, { error: 'invalid_request' })
        token(req, res).catch(() => json(res, 400, { error: 'invalid_request' }))
        return
      default:
        return json(res, 404, { error: 'not_found' })
    }
  })

  await new Promise<void>((resolve, reject) => {
    server.once('error', reject)
    server.listen(opts.port ?? 0, opts.listen, () => resolve())
  })
  const { port } = server.address() as AddressInfo
  issuer = `http://${opts.host}:${port}`
  return {
    issuer,
    clientId,
    clientSecret,
    users,
    close: () =>
      new Promise<void>((resolve) => {
        server.closeAllConnections()
        server.close(() => resolve())
      }),
  }
}
