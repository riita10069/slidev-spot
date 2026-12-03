import type { McpClient } from '../api/client'

// MCP clients for the settings screen's stories, latest approved first. One
// name is long, to see that rows wrap instead of overflowing.
export const sampleClients: McpClient[] = [
  { id: 'c_7f3a9e', name: 'formica-playbook', approvedAt: '2026-11-30T09:12:00Z' },
  {
    id: 'c_2b81d4',
    name: 'Claude Desktop on the shared design team laptop in the meeting room',
    approvedAt: '2026-11-18T15:40:00Z',
  },
  { id: 'c_09e1c2', name: 'Claude Code', approvedAt: '2026-10-02T08:05:00Z' },
]

// fakeMcpFetch answers the MCP client API from memory, like the server
// (revoke removes a client the caller approved, 404 otherwise), and passes
// every other call to rest, so it composes with the other fakes.
export function fakeMcpFetch(clients: McpClient[], rest: typeof fetch): typeof fetch {
  const cs = clients.map((x) => ({ ...x }))
  const reply = (status: number, body?: unknown) =>
    new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    })

  return async (input, init = {}) => {
    const path = String(input)
    const method = init.method ?? 'GET'
    let m: RegExpMatchArray | null
    if (method === 'GET' && path === '/api/oauth/clients') return reply(200, { clients: cs })
    if (method === 'DELETE' && (m = path.match(/^\/api\/oauth\/clients\/([^/]+)$/))) {
      const i = cs.findIndex((x) => x.id === decodeURIComponent(m![1]!))
      if (i < 0) return reply(404, { error: { code: 'not_found', message: 'Test message for not_found.' } })
      cs.splice(i, 1)
      return reply(204)
    }
    return rest(input, init)
  }
}
