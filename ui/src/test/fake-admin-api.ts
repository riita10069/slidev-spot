import type { Group, KpiWeek, User } from '../api/client'
import { kpiWeeks } from './admin-fixtures'

// fakeAdminFetch is an in-memory admin API with the server's rules (taken
// names, the last admin, read-only IdP groups), for stories that should work when clicked. It
// answers like fetch and keeps its own copy of the data. GET /api/admin/kpis
// answers the last ?weeks (default 12) of kpis.
export function fakeAdminFetch(me: User, users: User[], groups: Group[], kpis: KpiWeek[] = kpiWeeks): typeof fetch {
  const us = users.map((u) => ({ ...u }))
  const gs = groups.map((g) => ({ ...g, members: [...g.members] }))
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
    const body = init.body ? (JSON.parse(String(init.body)) as Record<string, string>) : {}
    let m: RegExpMatchArray | null
    if (method === 'GET' && path === '/api/me') return reply(200, me)
    if (method === 'DELETE' && path === '/api/session') return reply(204)
    if (method === 'GET' && path === '/api/admin/users') return reply(200, { users: us })
    if (method === 'GET' && path === '/api/admin/groups') return reply(200, { groups: gs })
    if (method === 'GET' && (m = path.match(/^\/api\/admin\/kpis(?:\?weeks=(\d{1,2}))?$/))) {
      const n = m[1] === undefined ? 12 : Number(m[1])
      if (n < 1 || n > 52) return fail(400, 'invalid_request')
      return reply(200, { weeks: kpis.slice(-n) })
    }
    if (method === 'POST' && path === '/api/admin/users') {
      const username = (body.username ?? '').trim().toLowerCase()
      if (!/^[a-z0-9._-]{1,64}$/.test(username)) return fail(400, 'invalid_username')
      const password = body.password ?? ''
      if (password.length < 8 || password.length > 72) return fail(400, 'invalid_password')
      // An SSO account of the same name does not take a local username.
      if (us.some((u) => u.source === 'local' && u.username === username)) return fail(409, 'username_taken')
      const user: User = { id: next++, username, role: body.role === 'admin' ? 'admin' : 'user', source: 'local' }
      us.push(user)
      return reply(201, user)
    }
    if (method === 'DELETE' && (m = path.match(/^\/api\/admin\/users\/(\d+)$/))) {
      const i = us.findIndex((u) => u.id === Number(m![1]))
      if (i < 0) return fail(404, 'not_found')
      if (us[i]!.role === 'admin' && us.filter((u) => u.role === 'admin').length === 1) {
        return fail(409, 'last_admin')
      }
      const [gone] = us.splice(i, 1)
      for (const g of gs) g.members = g.members.filter((x) => x.id !== gone!.id)
      return reply(204)
    }
    if (method === 'POST' && path === '/api/admin/groups') {
      const name = (body.name ?? '').trim()
      if (name === '' || [...name].length > 64) return fail(400, 'invalid_group_name')
      if (gs.some((g) => g.source === 'local' && g.name === name)) return fail(409, 'group_name_taken')
      const group: Group = { id: next++, name, source: 'local', members: [] }
      gs.push(group)
      return reply(201, group)
    }
    if (method === 'DELETE' && (m = path.match(/^\/api\/admin\/groups\/(\d+)$/))) {
      const i = gs.findIndex((g) => g.id === Number(m![1]))
      if (i < 0) return fail(404, 'not_found')
      if (gs[i]!.source === 'idp') return fail(409, 'idp_group')
      gs.splice(i, 1)
      return reply(204)
    }
    if ((m = path.match(/^\/api\/admin\/groups\/(\d+)\/members\/(\d+)$/))) {
      const g = gs.find((x) => x.id === Number(m![1]))
      const u = us.find((x) => x.id === Number(m![2]))
      if (!g || !u) return fail(404, 'not_found')
      if (g.source === 'idp') return fail(409, 'idp_group')
      g.members = g.members.filter((x) => x.id !== u.id)
      if (method === 'PUT') g.members.push(u)
      return reply(204)
    }
    return fail(404, 'not_found')
  }
}
