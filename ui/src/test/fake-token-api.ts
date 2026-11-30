import type { ApiToken, Me } from '../api/client'

// Tokens for the settings screen's stories. One name is long, to see that
// rows wrap instead of overflowing.
export const sampleTokens: ApiToken[] = [
  { id: 3, name: 'laptop CLI', createdAt: '2026-11-30T09:12:00Z' },
  { id: 2, name: 'Claude Code on the build server for the design team', createdAt: '2026-11-18T15:40:00Z' },
  { id: 1, name: 'MCP', createdAt: '2026-10-02T08:05:00Z' },
]

// fakeTokenFetch is an in-memory token API with the server's rules (a name
// of 1 to 64 characters, newest first), for stories that should work when
// clicked. It answers like fetch and keeps its own copy of the tokens.
export function fakeTokenFetch(me: Me, tokens: ApiToken[]): typeof fetch {
  const ts = tokens.map((x) => ({ ...x }))
  let next = 100
  const reply = (status: number, body?: unknown) =>
    new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })
  const fail = (status: number, code: string) => reply(status, { error: { code, message: `Test message for ${code}.` } })

  return async (input, init = {}) => {
    const path = String(input)
    const method = init.method ?? 'GET'
    let m: RegExpMatchArray | null
    if (method === 'GET' && path === '/api/me') return reply(200, me)
    if (method === 'DELETE' && path === '/api/session') return reply(204)
    if (method === 'GET' && path === '/api/tokens') return reply(200, { tokens: ts })
    if (method === 'POST' && path === '/api/tokens') {
      const body = JSON.parse(String(init.body ?? '{}')) as { name?: string }
      const name = (body.name ?? '').trim()
      if (name === '' || [...name].length > 64 || /[\u0000-\u001f\u007f]/.test(name)) {
        return fail(400, 'invalid_token_name')
      }
      const token = { id: next++, name, createdAt: new Date().toISOString().replace(/\.\d+Z$/, 'Z') }
      ts.unshift(token)
      const raw = `ssp_${'x'.repeat(39)}${String(token.id).padStart(4, '0')}`
      return reply(201, { ...token, token: raw })
    }
    if (method === 'DELETE' && (m = path.match(/^\/api\/tokens\/(\d+)$/))) {
      const i = ts.findIndex((x) => x.id === Number(m![1]))
      if (i < 0) return fail(404, 'not_found')
      ts.splice(i, 1)
      return reply(204)
    }
    return fail(404, 'not_found')
  }
}
