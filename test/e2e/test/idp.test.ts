import assert from 'node:assert/strict'
import { createHash, createPublicKey, randomBytes, verify } from 'node:crypto'
import { after, before, test } from 'node:test'

import { groups, startIdp, users, type Idp } from '../harness/idp.ts'

let idp: Idp
const redirectUri = 'http://localhost:3000/auth/oidc/callback'

before(async () => {
  idp = await startIdp({ listen: '127.0.0.1', host: '127.0.0.1', clientSecret: 's3cret/+=' })
})
after(() => idp.close())

const pkce = () => {
  const verifier = randomBytes(32).toString('base64url')
  return { verifier, challenge: createHash('sha256').update(verifier).digest('base64url') }
}

function authorizeUrl(params: Record<string, string>): string {
  const u = new URL(`${idp.issuer}/authorize`)
  for (const [k, v] of Object.entries(params)) u.searchParams.set(k, v)
  return u.href
}

const codeParams = (challenge: string, extra: Record<string, string> = {}) => ({
  response_type: 'code',
  client_id: idp.clientId,
  redirect_uri: redirectUri,
  scope: 'openid profile email groups',
  state: 'st',
  nonce: 'no',
  code_challenge: challenge,
  code_challenge_method: 'S256',
  ...extra,
})

async function codeFor(user: string, challenge: string): Promise<string> {
  const res = await fetch(authorizeUrl(codeParams(challenge, { login_hint: user })), { redirect: 'manual' })
  assert.equal(res.status, 302)
  const back = new URL(res.headers.get('location') ?? '')
  assert.equal(`${back.origin}${back.pathname}`, redirectUri)
  assert.equal(back.searchParams.get('state'), 'st')
  return back.searchParams.get('code') ?? ''
}

const basic = (id: string, secret: string) =>
  `Basic ${Buffer.from(`${encodeURIComponent(id)}:${encodeURIComponent(secret)}`).toString('base64')}`

function exchange(form: Record<string, string>, auth: string | null = basic(idp.clientId, idp.clientSecret)) {
  return fetch(`${idp.issuer}/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/x-www-form-urlencoded', ...(auth === null ? {} : { authorization: auth }) },
    body: new URLSearchParams(form),
  })
}

test('discovery names the endpoints under the issuer', async () => {
  const d = (await (await fetch(`${idp.issuer}/.well-known/openid-configuration`)).json()) as Record<string, unknown>
  assert.equal(d.issuer, idp.issuer)
  assert.equal(d.authorization_endpoint, `${idp.issuer}/authorize`)
  assert.equal(d.token_endpoint, `${idp.issuer}/token`)
  assert.equal(d.jwks_uri, `${idp.issuer}/jwks`)
  assert.deepEqual(d.code_challenge_methods_supported, ['S256'])
})

test('the issuer uses the host it was given, not the listen address', async () => {
  const other = await startIdp({ listen: '127.0.0.1', host: 'example.test' })
  try {
    assert.match(other.issuer, /^http:\/\/example\.test:\d+$/)
  } finally {
    await other.close()
  }
})

test('login_hint signs a user in over HTTP and the ID token verifies with the JWKS', async () => {
  const { verifier, challenge } = pkce()
  const code = await codeFor('chika', challenge)
  const res = await exchange({ grant_type: 'authorization_code', code, redirect_uri: redirectUri, code_verifier: verifier })
  assert.equal(res.status, 200)
  const { id_token: idToken } = (await res.json()) as { id_token: string }
  const [head, body, sig] = idToken.split('.') as [string, string, string]
  const header = JSON.parse(Buffer.from(head, 'base64url').toString()) as { alg: string; kid: string }
  assert.equal(header.alg, 'RS256')

  const { keys } = (await (await fetch(`${idp.issuer}/jwks`)).json()) as { keys: (import("node:crypto").JsonWebKey & { kid: string })[] }
  const jwk = keys.find((k) => k.kid === header.kid)
  assert.ok(jwk)
  const key = createPublicKey({ key: jwk, format: 'jwk' })
  assert.ok(verify('RSA-SHA256', Buffer.from(`${head}.${body}`), key, Buffer.from(sig, 'base64url')))

  const claims = JSON.parse(Buffer.from(body, 'base64url').toString()) as Record<string, unknown>
  assert.equal(claims.iss, idp.issuer)
  assert.equal(claims.aud, idp.clientId)
  assert.equal(claims.sub, 'idp-chika')
  assert.equal(claims.preferred_username, 'chika')
  assert.equal(claims.nonce, 'no')
  assert.deepEqual(claims.groups, ['sales', 'engineering'])
})

test('the client secret also works in the form', async () => {
  const { verifier, challenge } = pkce()
  const code = await codeFor('aiko', challenge)
  const res = await exchange(
    { grant_type: 'authorization_code', code, redirect_uri: redirectUri, code_verifier: verifier, client_id: idp.clientId, client_secret: idp.clientSecret },
    null,
  )
  assert.equal(res.status, 200)
})

test('the token endpoint refuses a wrong verifier, a reused code, another redirect URI and a wrong secret', async () => {
  const { verifier, challenge } = pkce()
  const form = (code: string, extra: Record<string, string> = {}) => ({
    grant_type: 'authorization_code',
    code,
    redirect_uri: redirectUri,
    code_verifier: verifier,
    ...extra,
  })

  const wrongVerifier = await exchange(form(await codeFor('ben', challenge), { code_verifier: pkce().verifier }))
  assert.equal(wrongVerifier.status, 400)
  assert.deepEqual(await wrongVerifier.json(), { error: 'invalid_grant' })

  const noVerifier = await exchange({ grant_type: 'authorization_code', code: await codeFor('ben', challenge), redirect_uri: redirectUri })
  assert.equal(noVerifier.status, 400)

  const code = await codeFor('ben', challenge)
  assert.equal((await exchange(form(code))).status, 200)
  assert.equal((await exchange(form(code))).status, 400, 'a code works once')

  const otherRedirect = await exchange(form(await codeFor('ben', challenge), { redirect_uri: 'http://localhost:3000/elsewhere' }))
  assert.equal(otherRedirect.status, 400)

  const wrongSecret = await exchange(form(await codeFor('ben', challenge)), basic(idp.clientId, 'nope'))
  assert.equal(wrongSecret.status, 401)
  assert.deepEqual(await wrongSecret.json(), { error: 'invalid_client' })
})

test('authorize refuses another client, plain PKCE, no PKCE and an unknown user', async () => {
  const { challenge } = pkce()
  const status = async (params: Record<string, string>) =>
    (await fetch(authorizeUrl(params), { redirect: 'manual' })).status
  assert.equal(await status(codeParams(challenge, { client_id: 'other', login_hint: 'aiko' })), 400)
  assert.equal(await status(codeParams(challenge, { code_challenge_method: 'plain', login_hint: 'aiko' })), 400)
  const { code_challenge: _, ...noChallenge } = codeParams(challenge, { login_hint: 'aiko' })
  assert.equal(await status(noChallenge), 400)
  assert.equal(await status(codeParams(challenge, { login_hint: 'nobody' })), 400)
})

test('without login_hint authorize shows one button per user that keeps the request', async () => {
  const { challenge } = pkce()
  const res = await fetch(authorizeUrl(codeParams(challenge, { state: 'a"<b>' })))
  assert.equal(res.status, 200)
  const html = await res.text()
  for (const u of users) assert.ok(html.includes(`>Sign in as ${u.name}</button>`), u.name)
  assert.ok(html.includes('value="a&quot;&lt;b&gt;"'), 'parameters are escaped')
  assert.ok(html.includes(`name="code_challenge" value="${challenge}"`))
})

test('the users are in the two groups', () => {
  const seen = new Set(users.flatMap((u) => u.groups))
  assert.deepEqual([...seen].sort(), [...groups].sort())
})
