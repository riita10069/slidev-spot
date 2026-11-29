import type { MessageKey } from '../i18n/en'

// The app's own JSON API under /api. Requests go to the same origin with the
// session cookie; a body is always JSON, which the server's write check
// requires.

export type Role = 'admin' | 'user'

export interface Me {
  id: number
  username: string
  role: Role
}

// ApiError carries the HTTP status and the stable code from the server's
// {"error": code} body ("network" when no answer came).
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
  ) {
    super(`${status} ${code}`)
    this.name = 'ApiError'
  }
}

let onUnauthenticated = () => {}

// setUnauthenticatedHandler sets what happens when any call finds the
// session gone (401 unauthenticated): the router sends the visitor to the
// sign-in page. A failed sign-in is 401 invalid_credentials and does not
// count.
export function setUnauthenticatedHandler(fn: () => void) {
  onUnauthenticated = fn
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network')
  }
  if (!res.ok) {
    let code = 'internal'
    try {
      const data = (await res.json()) as { error?: unknown }
      if (typeof data.error === 'string') code = data.error
    } catch {
      // Not JSON (a proxy's error page): keep "internal".
    }
    if (res.status === 401 && code === 'unauthenticated') onUnauthenticated()
    throw new ApiError(res.status, code)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const api = {
  signIn: (username: string, password: string) =>
    request<void>('POST', '/api/session', { username, password }),
  signOut: () => request<void>('DELETE', '/api/session'),
  me: () => request<Me>('GET', '/api/me'),
}

// errorKey maps an error to the message to show. A failed sign-in has one
// message whichever field was wrong.
export function errorKey(err: unknown): MessageKey {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'invalid_credentials':
      case 'invalid_request':
        return 'signin.error.failed'
      case 'too_many_attempts':
        return 'signin.error.throttled'
    }
  }
  return 'error.generic'
}
