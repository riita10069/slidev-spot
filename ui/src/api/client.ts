import type { MessageKey } from '../i18n/en'

// The app's own JSON API under /api. Requests go to the same origin with the
// session cookie; a body is always JSON, which the server's write check
// requires.

export type Role = 'admin' | 'user'

// A user is local (signs in with a password) or sso (the identity provider
// signs them in); the two are separate accounts even with the same username.
export type UserSource = 'local' | 'sso'

// A group is local (admins edit it) or idp (filled from the identity
// provider's groups at each sign-in, read-only here).
export type GroupSource = 'local' | 'idp'

export interface Me {
  id: number
  username: string
  role: Role
  source: UserSource
}

// A user as the admin API lists it; there is never a password field.
export type User = Me

// A group with its members, as the admin API lists it.
export interface Group {
  id: number
  name: string
  source: GroupSource
  members: User[]
}

// A personal API token as the API lists it: the token itself is never
// listed. createdAt is an RFC 3339 time in UTC.
export interface ApiToken {
  id: number
  name: string
  createdAt: string
}

// The answer that creates a token is the only one with the token in it.
export interface CreatedApiToken extends ApiToken {
  token: string
}

// An MCP client the signed-in user allowed to act as them, as the API lists
// it, latest approved first. id is the OAuth client ID the client registered
// with; approvedAt is an RFC 3339 time in UTC.
export interface McpClient {
  id: string
  name: string
  approvedAt: string
}

// A deck as the API shows it. updatedAt is an RFC 3339 time in UTC; the
// list comes newest first, and search results in the server's order. tags
// come from the slides' headmatter (never null). snippet, only in search
// results, is the slides' plain text (markup left out) around the first match. frameUrl, only from getDeck,
// opens the deck's SPA on the decks origin with a grant that lasts a
// minute, so every visit to a deck page asks for a new one.
export interface Deck {
  id: string
  name: string
  title: string
  tags: string[]
  url: string
  updatedAt: string
  // version is the number of the version shown: the deck's latest, or on
  // getVersion the one asked for, with latestVersion the deck's newest.
  version: number
  latestVersion?: number
  snippet?: string
  frameUrl?: string
  // viewKey, with frameUrl, records this one opening (recordView).
  viewKey?: string
  // owner says whether the caller owns the deck; visibility, only for the
  // owner, is who else may see it.
  owner?: boolean
  visibility?: Visibility
}

// One version of a deck in its history, newest first. publishedAt is RFC
// 3339 in UTC; publishedBy, the publisher's username, is left out signed
// out; restoredFrom, set for a rollback, is the version it brought back.
// latest marks the deck's newest version.
export interface DeckVersion {
  version: number
  title: string
  publishedAt: string
  publishedBy?: string
  restoredFrom?: number
  url: string
  latest: boolean
}

// Who besides the owner may see a deck: only the owner (private), members
// of chosen groups, everyone signed in, or anyone, signed out too.
export type VisibilityLevel = 'private' | 'groups' | 'signed_in' | 'public'

// A group without its members, as a deck's visibility and the group picker
// show it.
export interface DeckGroup {
  id: number
  name: string
  source: GroupSource
}

// A deck's visibility; groups is [] for every level but groups.
export interface Visibility {
  level: VisibilityLevel
  groups: DeckGroup[]
}

// A share link as its owner lists it, newest first; times are RFC 3339 in
// UTC. version is the version the link shows: the one it is pinned to, or
// 'latest' when it follows the deck's latest version. The link's URL is only
// in the answer that creates it.
export interface ShareLink {
  id: number
  version: number | 'latest'
  createdAt: string
  expiresAt: string
}

export interface CreatedShareLink extends ShareLink {
  url: string
}

// A deck as the holder of a share link sees it: no ID, name or owner.
export interface SharedDeck {
  title: string
  tags: string[]
  updatedAt: string
  expiresAt: string
  frameUrl: string
  viewKey: string
}

// The views of a deck, for its owner only. total counts every opening;
// days are the last 30 local days, the oldest first, each with its opens
// (date is YYYY-MM-DD); recent are the latest 20 opens, the newest first,
// each with when (RFC 3339, UTC), the version opened and the signed-in
// viewer's username (left out when nobody signed in opened it: signed out,
// with a share link, or a user deleted since).
export interface DeckStats {
  total: number
  days: { date: string; opens: number }[]
  recent: { openedAt: string; version: number; openedBy?: string }[]
}

// What the stats count: one version (left out for every version), without
// the owner's own views, with days in tz minutes east of UTC.
export interface DeckStatsQuery {
  version?: number
  excludeOwn?: boolean
  tz?: number
}

// statsPath is the stats' path with only the parts of the query given.
function statsPath(id: string, { version, excludeOwn, tz }: DeckStatsQuery): string {
  const params = new URLSearchParams()
  if (version !== undefined) params.set('version', String(version))
  if (excludeOwn) params.set('excludeOwn', '1')
  if (tz !== undefined) params.set('tz', String(tz))
  const query = params.toString()
  return `/api/decks/${encodeURIComponent(id)}/stats${query ? `?${query}` : ''}`
}

// The kinds of operation a KPI week counts (publish is a deck's first
// version and its later ones together) and the entry points they came
// through, in the order the server reports them.
export const kpiKinds = ['publish', 'open', 'search', 'visibility', 'restore', 'delete'] as const
export type KpiKind = (typeof kpiKinds)[number]
export const kpiEntries = ['screen', 'cli', 'mcp'] as const
export type KpiEntry = (typeof kpiEntries)[number]

// One ISO week of usage, for admins: week is "2026-W48", start its Monday
// (YYYY-MM-DD, UTC). decksPublished counts the decks' first versions,
// decksOpened the openings, operations every kind; the share is the part
// of the operations that came through the CLI or MCP, null when there were
// none. counts has every kind and entry, 0 when none happened.
export interface KpiWeek {
  week: string
  start: string
  decksPublished: number
  decksOpened: number
  operations: number
  aiClientOperationShare: number | null
  counts: Record<KpiKind, Record<KpiEntry, number>>
}

// What to look for: words in the title, text or tags, and one tag that
// every result has. Either may be left out or empty.
export interface DeckQuery {
  q?: string
  tag?: string
}

// decksPath is /api/decks with only the parts of the query that say
// something, so an empty query is the plain list.
function decksPath({ q, tag }: DeckQuery): string {
  const params = new URLSearchParams()
  if (q?.trim()) params.set('q', q)
  if (tag?.trim()) params.set('tag', tag)
  const query = params.toString()
  return query ? `/api/decks?${query}` : '/api/decks'
}

// ApiError carries the HTTP status and the stable code from the server's
// {"error": {"code": ..., "message": ...}} body ("network" when no answer
// came). The UI shows its own translated text for the code, not the
// server's English message.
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
      const data = (await res.json()) as { error?: { code?: unknown } | null }
      if (typeof data.error?.code === 'string') code = data.error.code
    } catch {
      // Not JSON (a proxy's error page): keep "internal".
    }
    if (res.status === 401 && code === 'unauthenticated') onUnauthenticated()
    throw new ApiError(res.status, code)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

// recordView records one opening of a deck from the viewKey that came with
// its frameUrl. It is fire-and-forget: nothing waits for it, it outlives
// the page (keepalive), and any failure, a 401 too, is dropped, so a view
// that is not recorded never changes what the viewer sees.
function recordView(key: string) {
  try {
    fetch('/api/views', {
      method: 'POST',
      credentials: 'same-origin',
      keepalive: true,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key }),
    })
      // Reading the answer to its end finishes the request; one left unread
      // is cut off when the viewer leaves the page, and Chrome lists it as a
      // failed request (net::ERR_ABORTED) though the view was recorded.
      .then((res) => res.arrayBuffer())
      .catch(() => {})
  } catch {
    // No fetch at all: the view goes unrecorded.
  }
}

export const api = {
  signIn: (username: string, password: string) =>
    request<void>('POST', '/api/session', { username, password }),
  signOut: () => request<void>('DELETE', '/api/session'),
  me: () => request<Me>('GET', '/api/me'),
  listUsers: async () => (await request<{ users: User[] }>('GET', '/api/admin/users')).users,
  createUser: (username: string, password: string, role: Role) =>
    request<User>('POST', '/api/admin/users', { username, password, role }),
  deleteUser: (id: number) => request<void>('DELETE', `/api/admin/users/${id}`),
  listGroups: async () => (await request<{ groups: Group[] }>('GET', '/api/admin/groups')).groups,
  createGroup: (name: string) => request<Group>('POST', '/api/admin/groups', { name }),
  deleteGroup: (id: number) => request<void>('DELETE', `/api/admin/groups/${id}`),
  addMember: (groupId: number, userId: number) =>
    request<void>('PUT', `/api/admin/groups/${groupId}/members/${userId}`),
  removeMember: (groupId: number, userId: number) =>
    request<void>('DELETE', `/api/admin/groups/${groupId}/members/${userId}`),
  listTokens: async () => (await request<{ tokens: ApiToken[] }>('GET', '/api/tokens')).tokens,
  createToken: (name: string) => request<CreatedApiToken>('POST', '/api/tokens', { name }),
  revokeToken: (id: number) => request<void>('DELETE', `/api/tokens/${id}`),
  listMcpClients: async () => (await request<{ clients: McpClient[] }>('GET', '/api/oauth/clients')).clients,
  // A client ID is chosen at registration, so it is escaped like a deck ID.
  revokeMcpClient: (id: string) => request<void>('DELETE', `/api/oauth/clients/${encodeURIComponent(id)}`),
  listDecks: async () => (await request<{ decks: Deck[] }>('GET', '/api/decks')).decks,
  searchDecks: async (query: DeckQuery) => (await request<{ decks: Deck[] }>('GET', decksPath(query))).decks,
  getDeck: (id: string) => request<Deck & { frameUrl: string }>('GET', `/api/decks/${encodeURIComponent(id)}`),
  // deleteDeck removes the caller's own deck for good: every version, share
  // link and view count. Anyone else's deck, or one already gone, is a 404.
  deleteDeck: (id: string) => request<void>('DELETE', `/api/decks/${encodeURIComponent(id)}`),
  listVersions: async (id: string) =>
    (await request<{ versions: DeckVersion[] }>('GET', `/api/decks/${encodeURIComponent(id)}/versions`)).versions,
  getVersion: (id: string, n: number | string) =>
    request<Deck & { frameUrl: string; latestVersion: number }>(
      'GET',
      `/api/decks/${encodeURIComponent(id)}/versions/${encodeURIComponent(String(n))}`,
    ),
  // rollback adds a new latest version with version n's content and answers
  // the deck at it.
  rollback: (id: string, n: number) =>
    request<Deck>('POST', `/api/decks/${encodeURIComponent(id)}/rollback`, { version: n }),
  getVisibility: (id: string) => request<Visibility>('GET', `/api/decks/${encodeURIComponent(id)}/visibility`),
  setVisibility: (id: string, level: VisibilityLevel, groups: number[] = []) =>
    request<Visibility>('PUT', `/api/decks/${encodeURIComponent(id)}/visibility`, { level, groups }),
  myGroups: async () => (await request<{ groups: DeckGroup[] }>('GET', '/api/me/groups')).groups,
  listLinks: async (id: string) =>
    (await request<{ links: ShareLink[] }>('GET', `/api/decks/${encodeURIComponent(id)}/links`)).links,
  // expiresIn is in seconds, from an hour to 90 days; version pins the link
  // to that version, 'latest' makes it follow the deck's latest version.
  createLink: (id: string, expiresIn: number, version: number | 'latest') =>
    request<CreatedShareLink>('POST', `/api/decks/${encodeURIComponent(id)}/links`, { expiresIn, version }),
  revokeLink: (id: string, linkId: number) =>
    request<void>('DELETE', `/api/decks/${encodeURIComponent(id)}/links/${linkId}`),
  getShared: (token: string) => request<SharedDeck>('GET', `/api/shared/${encodeURIComponent(token)}`),
  getDeckStats: (id: string, query: DeckStatsQuery = {}) => request<DeckStats>('GET', statsPath(id, query)),
  // The last weeks of usage (1 to 52, the server's 12 when left out),
  // oldest first and the current week last. Admins only.
  getKpis: async (weeks?: number) =>
    (await request<{ weeks: KpiWeek[] }>('GET', `/api/admin/kpis${weeks === undefined ? '' : `?weeks=${weeks}`}`))
      .weeks,
  recordView,
}

const adminErrors = [
  'username_taken',
  'invalid_username',
  'invalid_password',
  'invalid_role',
  'group_name_taken',
  'invalid_group_name',
  'last_admin',
  'forbidden',
  'not_found',
  'idp_group',
] as const

// adminErrorKey maps an admin API error to its message; any other failure
// gets the generic one.
export function adminErrorKey(err: unknown): MessageKey {
  if (err instanceof ApiError && (adminErrors as readonly string[]).includes(err.code)) {
    return `admin.error.${err.code as (typeof adminErrors)[number]}`
  }
  return 'error.generic'
}

const tokenErrors = ['invalid_token_name', 'not_found'] as const

// tokenErrorKey maps a token API error to its message; any other failure
// gets the generic one.
export function tokenErrorKey(err: unknown): MessageKey {
  if (err instanceof ApiError && (tokenErrors as readonly string[]).includes(err.code)) {
    return `settings.error.${err.code as (typeof tokenErrors)[number]}`
  }
  return 'error.generic'
}

const mcpClientErrors = ['not_found'] as const

// mcpClientErrorKey maps an MCP client API error to its message; any other
// failure gets the generic one.
export function mcpClientErrorKey(err: unknown): MessageKey {
  if (err instanceof ApiError && (mcpClientErrors as readonly string[]).includes(err.code)) {
    return `settings.mcp.error.${err.code as (typeof mcpClientErrors)[number]}`
  }
  return 'error.generic'
}

const shareErrors = ['invalid_groups', 'invalid_expiry', 'invalid_version'] as const

// shareErrorKey maps a visibility, share-link or rollback API error to its message;
// any other failure gets the generic one.
export function shareErrorKey(err: unknown): MessageKey {
  if (err instanceof ApiError && (shareErrors as readonly string[]).includes(err.code)) {
    return `share.error.${err.code as (typeof shareErrors)[number]}`
  }
  return 'error.generic'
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
