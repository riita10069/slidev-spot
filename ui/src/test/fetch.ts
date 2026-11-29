import { vi } from 'vitest'

export interface Call {
  method: string
  path: string
  init: RequestInit
}

type Route = (call: Call) => Response | Promise<Response>

export function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

// mockFetch replaces fetch with routes keyed by "METHOD /path" and records
// every call. An unrouted call fails the test with a 599.
export function mockFetch(routes: Record<string, Route>) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: string, init: RequestInit = {}) => {
      const call = { method: init.method ?? 'GET', path: input, init }
      calls.push(call)
      const route = routes[`${call.method} ${call.path}`]
      return route ? route(call) : json(599, { error: `unrouted ${call.method} ${call.path}` })
    }),
  )
  return calls
}
