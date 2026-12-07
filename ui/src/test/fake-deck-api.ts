import type { CreatedShareLink, Deck, DeckGroup, DeckStats, DeckVersion, Me, ShareLink, Visibility } from '../api/client'

// Decks for the stories, newest first as the API lists them. One title is
// long and one is Japanese, to see that cards wrap instead of overflowing;
// two share the tag sales. The viewer owns the first two (one private, one
// shared with a group) and not the third. The first is at version 3, a
// rollback to version 1 (see sampleVersions).
export const sampleDecks: Deck[] = [
  {
    id: '3f9c2a1b7d4e5a60',
    name: 'q4-sales-pitch',
    title: 'Q4 proposal for the retail team',
    tags: ['sales', 'q4'],
    url: '/decks/3f9c2a1b7d4e5a60',
    updatedAt: '2026-11-30T12:00:00Z',
    version: 3,
    owner: true,
    visibility: { level: 'private', groups: [] },
  },
  {
    id: '8a7b6c5d4e3f2a10',
    name: 'onboarding',
    title: '新しく入った人のための開発環境の作り方と、チームの決まりごと',
    tags: ['導入', 'onboarding'],
    url: '/decks/8a7b6c5d4e3f2a10',
    updatedAt: '2026-11-18T12:00:00Z',
    version: 1,
    owner: true,
    visibility: { level: 'groups', groups: [{ id: 2, name: '開発チーム', source: 'local' }] },
  },
  {
    id: '0123456789abcdef',
    name: 'design-system-review-for-the-whole-product-organisation',
    title: 'A design system review for the whole product organisation, with every component we ship',
    tags: ['design', 'sales'],
    url: '/decks/0123456789abcdef',
    updatedAt: '2026-10-02T12:00:00Z',
    version: 2,
    owner: false,
  },
]

// The viewer's own groups, the ones a deck may be shared with. One name is
// long, to see that a checkbox's label wraps.
export const sampleGroups: DeckGroup[] = [
  { id: 1, name: 'Sales', source: 'local' },
  { id: 2, name: '開発チーム', source: 'local' },
  { id: 3, name: 'Everyone in the product organisation, from design to support', source: 'idp' },
]

// The first sample deck's versions, newest first as the API lists them:
// version 3 brought version 1 back, after version 2 changed the title.
export const sampleVersions: DeckVersion[] = [
  {
    version: 3,
    title: 'Q4 proposal for the retail team',
    publishedAt: '2026-11-30T12:00:00Z',
    publishedBy: 'aiko',
    restoredFrom: 1,
    url: '/decks/3f9c2a1b7d4e5a60/versions/3',
    latest: true,
  },
  {
    version: 2,
    title: 'Q4 proposal, with the numbers from the first draft of the plan',
    publishedAt: '2026-11-24T09:30:00Z',
    publishedBy: 'aiko',
    url: '/decks/3f9c2a1b7d4e5a60/versions/2',
    latest: false,
  },
  {
    version: 1,
    title: 'Q4 proposal for the retail team',
    publishedAt: '2026-11-20T15:00:00Z',
    publishedBy: 'aiko',
    url: '/decks/3f9c2a1b7d4e5a60/versions/1',
    latest: false,
  },
]

// versionsOf makes up the history of a deck at version n: one upload a
// week, the newest when the deck was updated, by the viewer for a deck
// they own and by ben for anyone else's.
function versionsOf(me: Me, d: Deck): DeckVersion[] {
  const at = new Date(d.updatedAt).getTime()
  return Array.from({ length: d.version }, (_, i) => {
    const n = d.version - i
    return {
      version: n,
      title: d.title,
      publishedAt: new Date(at - i * 7 * 24 * 3600 * 1000).toISOString().replace(/\.\d+Z$/, 'Z'),
      publishedBy: d.owner ? me.username : 'ben',
      url: `/decks/${d.id}/versions/${n}`,
      latest: i === 0,
    }
  })
}

// The first sample deck's views: 30 days to 2026-11-30 with a busy week
// after each version, and the latest opens, newest first, across its three
// versions: some by aiko (who owns it, so leaving out the owner's own views
// drops them), some not named (signed out, with a share link, or a user
// deleted since), and one long username, to see that a row wraps.
const dailyOpens = [0, 1, 0, 2, 0, 0, 1, 3, 5, 4, 2, 1, 0, 0, 1, 0, 2, 6, 9, 7, 4, 2, 3, 1, 0, 0, 4, 8, 12, 6]
export const sampleStats: DeckStats = {
  total: 96,
  days: dailyOpens.map((opens, i) => ({ date: `2026-11-${String(i + 1).padStart(2, '0')}`, opens })),
  recent: [
    { openedAt: '2026-11-30T18:42:00Z', version: 3, openedBy: 'ben' },
    { openedAt: '2026-11-30T16:05:00Z', version: 3 },
    { openedAt: '2026-11-30T13:20:00Z', version: 3, openedBy: 'aiko' },
    { openedAt: '2026-11-28T09:15:00Z', version: 2, openedBy: 'hanako.yamada-retail-planning-osaka' },
    { openedAt: '2026-11-27T22:48:00Z', version: 2 },
    { openedAt: '2026-11-21T08:30:00Z', version: 1, openedBy: 'aiko' },
  ],
}

// noStats are the views of a deck nobody opened yet.
export const noStats: DeckStats = { total: 0, days: sampleStats.days.map((d) => ({ ...d, opens: 0 })), recent: [] }

// scaled is stats with every count times f, rounded, and only the recent
// opens that keep accepts: what the fake shows for one version, or without the
// viewer's own views.
function scaled(st: DeckStats, f: number, keep: (open: DeckStats['recent'][number]) => boolean): DeckStats {
  const r = (n: number) => Math.round(n * f)
  return {
    total: r(st.total),
    days: st.days.map((d) => ({ ...d, opens: r(d.opens) })),
    recent: st.recent.filter(keep).map((o) => ({ ...o })),
  }
}

// Live share links of a deck, newest first, for the stories.
export const sampleLinks: ShareLink[] = [
  { id: 2, version: 2, createdAt: '2026-11-30T09:00:00Z', expiresAt: '2026-12-07T09:00:00Z' },
  { id: 1, version: 'latest', createdAt: '2026-11-20T15:30:00Z', expiresAt: '2027-02-18T15:30:00Z' },
]

// The slides' text of each sample deck, for the fake search to look in.
const sampleBodies: Record<string, string> = {
  '3f9c2a1b7d4e5a60': '# Q4 proposal\nWhat the retail team gets: faster checkout and one dashboard for every store.',
  '8a7b6c5d4e3f2a10': '# 開発環境\nまずリポジトリを clone して、make deps を実行します。困ったらチャンネルで聞いてください。',
  '0123456789abcdef': '# Components\nButtons, inputs, cards and the colour tokens that every product team ships with.',
}

// search filters decks as the server would, roughly: every word of q in the
// title, text or tags (any case), and tag among the tags. A hit with words
// gets a snippet: the text from a little before the first word.
function search(decks: Deck[], q: string, tag: string): Deck[] {
  const terms = q.toLowerCase().split(/\s+/).filter(Boolean)
  const wanted = tag.toLowerCase()
  return decks.flatMap((d) => {
    const body = sampleBodies[d.id] ?? ''
    const text = [d.title, body, ...d.tags].join('\n').toLowerCase()
    if (wanted && !d.tags.some((t) => t.toLowerCase() === wanted)) return []
    if (!terms.every((term) => text.includes(term))) return []
    if (terms.length === 0) return [d]
    const at = Math.max(0, body.toLowerCase().indexOf(terms[0]!))
    const start = Math.max(0, at - 20)
    return [{ ...d, snippet: (start > 0 ? '…' : '') + body.slice(start, start + 120) }]
  })
}

// demoDeckURL stands in for a deck's SPA: three slides that the arrow keys,
// Space and Page Up/Down turn, so a story shows that focus reached the frame.
export const demoDeckURL =
  'data:text/html;charset=utf-8,' +
  encodeURIComponent(`<!doctype html><html><head><style>
html,body{margin:0;height:100%;font-family:system-ui,sans-serif;background:#111;color:#f3f3f5}
section{display:none;height:100%;place-items:center;text-align:center}section.on{display:grid}
h1{font-size:8vw;margin:0}p{font-size:3vw;opacity:.7}
</style></head><body>
<section class="on"><div><h1>Slide 1</h1><p>Press → or Space</p></div></section>
<section><div><h1>Slide 2</h1><p>← goes back</p></div></section>
<section><div><h1>Slide 3</h1><p>The end</p></div></section>
<script>
const s=[...document.querySelectorAll('section')];let i=0;
const go=(d)=>{s[i].classList.remove('on');i=Math.max(0,Math.min(s.length-1,i+d));s[i].classList.add('on')};
addEventListener('keydown',(e)=>{if(['ArrowRight','ArrowDown',' ','PageDown'].includes(e.key)){go(1);e.preventDefault()}
if(['ArrowLeft','ArrowUp','PageUp'].includes(e.key)){go(-1);e.preventDefault()}});
</script></body></html>`)

const levels = ['private', 'groups', 'signed_in', 'public']
const minLinkTTL = 3600
const maxLinkTTL = 90 * 24 * 3600

// fakeDeckFetch is an in-memory deck API for stories that should work when
// clicked: the list, a search with ?q= and ?tag=, one deck with a frame
// URL, and 404 for any other id. For the decks the viewer owns it also
// keeps the visibility (with the server's rules: groups only for the groups
// level, and only the viewer's own) and share links (an hour to 90 days,
// pinned to a version or following the latest), and answers a link's token on /api/shared/ (seeded links have the token
// fake-share-token-<id>). Anyone else's deck is a 404 there, as on the
// server. share sets the viewer's groups and seeds links by deck id.
// Every deck has versions (share.versions by deck id, or the made-up ones
// of versionsOf, sampleVersions for the first sample deck): their list, each
// one as a deck, and for the viewer's own decks a rollback, which adds a
// new latest version with the chosen one's title. Each deck or shared deck
// it answers has a new viewKey, which POST /api/views records once. The
// viewer's own decks have stats (share.stats by deck id, sampleStats for the
// first sample deck, noStats for the rest): version n of N gets n / (1 + …
// + N) of every count and only that version's recent opens, and leaving
// out the viewer's own views 4/5 of the counts and none of the recent opens
// by the viewer's username.
// The viewer may DELETE their own deck, which takes its versions, links and
// stats with it; anyone else's deck is a 404 there.
export function fakeDeckFetch(
  me: Me,
  given: Deck[],
  frameUrl = demoDeckURL,
  share: {
    groups?: DeckGroup[]
    links?: Record<string, ShareLink[]>
    versions?: Record<string, DeckVersion[]>
    stats?: Record<string, DeckStats>
  } = {},
): typeof fetch {
  // Copies, so that a rollback changes this fake's decks only.
  const decks = given.map((d) => ({ ...d }))
  const history = new Map<string, DeckVersion[]>(
    decks.map((d) => [
      d.id,
      (share.versions?.[d.id] ?? (d.id === sampleDecks[0]!.id ? sampleVersions : versionsOf(me, d))).map((v) => ({ ...v })),
    ]),
  )
  const groups = share.groups ?? sampleGroups
  const visibility = new Map<string, Visibility>(
    decks.filter((d) => d.owner).map((d) => [d.id, d.visibility ?? { level: 'private', groups: [] }]),
  )
  const links = new Map<string, (ShareLink & { token: string })[]>(
    Object.entries(share.links ?? {}).map(([id, ls]) => [id, ls.map((l) => ({ ...l, token: `fake-share-token-${l.id}` }))]),
  )
  let nextLink = 100
  // Every deck or shared deck answered comes with a new view key, as every
  // grant is new; POST /api/views takes each one once.
  let nextView = 1
  const viewKeys = new Set<string>()
  const keyed = () => {
    const key = `fake-view-key-${nextView++}`
    viewKeys.add(key)
    return key
  }
  const iso = (ms: number) => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z')
  const listed = ({ id, version, createdAt, expiresAt }: ShareLink): ShareLink => ({ id, version, createdAt, expiresAt })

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
    if (method === 'GET' && path === '/api/decks') return reply(200, { decks })
    if (method === 'GET' && path.startsWith('/api/decks?')) {
      const params = new URLSearchParams(path.slice('/api/decks?'.length))
      return reply(200, { decks: search(decks, params.get('q') ?? '', params.get('tag') ?? '') })
    }
    if (method === 'DELETE' && (m = path.match(/^\/api\/decks\/([^/]+)$/))) {
      // Only the owner may delete, and anyone else's deck is a 404 as a
      // missing one is; with it go its visibility, links and history.
      const deckId = decodeURIComponent(m[1]!)
      const i = decks.findIndex((d) => d.id === deckId && d.owner)
      if (i < 0) return fail(404, 'not_found')
      decks.splice(i, 1)
      visibility.delete(deckId)
      links.delete(deckId)
      history.delete(deckId)
      return reply(204)
    }
    if (method === 'GET' && (m = path.match(/^\/api\/decks\/([^/]+)$/))) {
      const deck = decks.find((d) => d.id === decodeURIComponent(m![1]!))
      if (!deck) return fail(404, 'not_found')
      const v = visibility.get(deck.id)
      return reply(200, { ...deck, ...(v ? { visibility: v } : {}), frameUrl, viewKey: keyed() })
    }
    if (method === 'GET' && (m = path.match(/^\/api\/decks\/([^/?]+)\/stats(?:\?(.*))?$/))) {
      const deck = decks.find((d) => d.id === decodeURIComponent(m![1]!))
      if (!deck?.owner) return fail(404, 'not_found')
      const params = new URLSearchParams(m[2] ?? '')
      const vs = history.get(deck.id)!
      let f = 1
      let version: number | undefined
      if (params.has('version')) {
        const n = Number(params.get('version'))
        if (!vs.some((v) => v.version === n)) return fail(400, 'invalid_request')
        f = n / ((vs.length * (vs.length + 1)) / 2)
        version = n
      }
      const excludeOwn = params.get('excludeOwn') === '1'
      if (excludeOwn) f *= 0.8
      const st = share.stats?.[deck.id] ?? (deck.id === sampleDecks[0]!.id ? sampleStats : noStats)
      const keep = (o: DeckStats['recent'][number]) =>
        (version === undefined || o.version === version) && !(excludeOwn && o.openedBy === me.username)
      return reply(200, scaled(st, f, keep))
    }
    if ((m = path.match(/^\/api\/decks\/([^/]+)\/(versions|rollback)(?:\/([^/]+))?$/))) {
      const deck = decks.find((d) => d.id === decodeURIComponent(m![1]!))
      const vs = deck ? history.get(deck.id)! : []
      if (!deck) return fail(404, 'not_found')
      if (m[2] === 'versions' && !m[3] && method === 'GET') return reply(200, { versions: vs })
      if (m[2] === 'versions' && m[3] && method === 'GET') {
        const v = vs.find((v) => String(v.version) === m![3])
        if (!v) return fail(404, 'not_found')
        const vis = visibility.get(deck.id)
        return reply(200, {
          ...deck,
          ...(vis ? { visibility: vis } : {}),
          title: v.title,
          version: v.version,
          latestVersion: deck.version,
          url: v.url,
          updatedAt: v.publishedAt,
          frameUrl,
          viewKey: keyed(),
        })
      }
      if (m[2] === 'rollback' && !m[3] && method === 'POST') {
        if (!deck.owner) return fail(404, 'not_found')
        const body = JSON.parse(String(init.body ?? 'null')) as { version?: unknown } | null
        const chosen = vs.find((v) => v.version === body?.version)
        if (!chosen) return fail(400, 'invalid_version')
        const n = deck.version + 1
        const at = iso(Date.now())
        for (const v of vs) v.latest = false
        vs.unshift({
          version: n,
          title: chosen.title,
          publishedAt: at,
          publishedBy: me.username,
          restoredFrom: chosen.version,
          url: `/decks/${deck.id}/versions/${n}`,
          latest: true,
        })
        Object.assign(deck, { version: n, title: chosen.title, updatedAt: at })
        return reply(201, { ...deck, visibility: visibility.get(deck.id) })
      }
      return fail(405, 'method_not_allowed')
    }
    if (method === 'GET' && path === '/api/me/groups') return reply(200, { groups })
    if (method === 'POST' && path === '/api/views') {
      const body = JSON.parse(String(init.body ?? 'null')) as { key?: unknown } | null
      if (typeof body?.key !== 'string') return fail(400, 'invalid_request')
      if (!viewKeys.delete(body.key)) return fail(404, 'not_found')
      return reply(204)
    }
    if ((m = path.match(/^\/api\/shared\/([^/]+)$/)) && method === 'GET') {
      const token = decodeURIComponent(m[1]!)
      for (const [deckId, ls] of links) {
        const link = ls.find((l) => l.token === token)
        const deck = decks.find((d) => d.id === deckId)
        if (link && deck) {
          const { title, tags, updatedAt } = deck
          return reply(200, { title, tags, updatedAt, expiresAt: link.expiresAt, frameUrl, viewKey: keyed() })
        }
      }
      return fail(404, 'not_found')
    }
    if ((m = path.match(/^\/api\/decks\/([^/]+)\/(visibility|links)(?:\/(\d+))?$/))) {
      const deckId = decodeURIComponent(m[1]!)
      const current = visibility.get(deckId)
      if (!current) return fail(404, 'not_found')
      const body = JSON.parse(String(init.body ?? 'null')) as Record<string, unknown> | null
      if (m[2] === 'visibility' && !m[3]) {
        if (method === 'GET') return reply(200, current)
        if (method !== 'PUT') return fail(405, 'method_not_allowed')
        const level = String(body?.level ?? '')
        const ids = Array.isArray(body?.groups) ? (body.groups as number[]) : []
        if (!levels.includes(level)) return fail(400, 'invalid_visibility')
        if (level !== 'groups' && ids.length > 0) return fail(400, 'invalid_visibility')
        const chosen = groups.filter((g) => ids.includes(g.id))
        if (level === 'groups' && (ids.length === 0 || chosen.length !== new Set(ids).size)) {
          return fail(400, 'invalid_groups')
        }
        const v: Visibility = { level: level as Visibility['level'], groups: chosen }
        visibility.set(deckId, v)
        return reply(200, v)
      }
      if (m[2] === 'links') {
        const ls = links.get(deckId) ?? []
        links.set(deckId, ls)
        if (!m[3] && method === 'GET') return reply(200, { links: ls.map(listed) })
        if (!m[3] && method === 'POST') {
          const seconds = body?.expiresIn ?? 7 * 24 * 3600
          if (typeof seconds !== 'number' || !Number.isInteger(seconds) || seconds < minLinkTTL || seconds > maxLinkTTL) {
            return fail(400, 'invalid_expiry')
          }
          // A number pins that version, 'latest' follows the latest; none
          // pins the deck's latest version now.
          const deck = decks.find((d) => d.id === deckId)!
          const version = body?.version ?? deck.version
          if (version !== 'latest' && typeof version !== 'number') return fail(400, 'invalid_request')
          if (version !== 'latest' && !history.get(deckId)?.some((v) => v.version === version)) {
            return fail(400, 'invalid_version')
          }
          const now = Date.now()
          const id = nextLink++
          const token = `fake-share-token-${id}`
          const link = { id, version: version as ShareLink['version'], createdAt: iso(now), expiresAt: iso(now + seconds * 1000), token }
          ls.unshift(link)
          const origin = globalThis.location?.origin ?? 'http://localhost:8080'
          const created: CreatedShareLink = { ...listed(link), url: `${origin}/s/${token}` }
          return reply(201, created)
        }
        if (m[3] && method === 'DELETE') {
          const i = ls.findIndex((l) => l.id === Number(m![3]))
          if (i < 0) return fail(404, 'not_found')
          ls.splice(i, 1)
          return reply(204)
        }
      }
    }
    return fail(404, 'not_found')
  }
}
