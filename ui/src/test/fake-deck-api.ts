import type { CreatedShareLink, Deck, DeckGroup, Me, ShareLink, Visibility } from '../api/client'

// Decks for the stories, newest first as the API lists them. One title is
// long and one is Japanese, to see that cards wrap instead of overflowing;
// two share the tag sales. The viewer owns the first two (one private, one
// shared with a group) and not the third.
export const sampleDecks: Deck[] = [
  {
    id: '3f9c2a1b7d4e5a60',
    name: 'q4-sales-pitch',
    title: 'Q4 proposal for the retail team',
    tags: ['sales', 'q4'],
    url: '/decks/3f9c2a1b7d4e5a60',
    updatedAt: '2026-11-30T12:00:00Z',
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

// Live share links of a deck, newest first, for the stories.
export const sampleLinks: ShareLink[] = [
  { id: 2, createdAt: '2026-11-30T09:00:00Z', expiresAt: '2026-12-07T09:00:00Z' },
  { id: 1, createdAt: '2026-11-20T15:30:00Z', expiresAt: '2027-02-18T15:30:00Z' },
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
// level, and only the viewer's own) and share links (an hour to 90 days),
// and answers a link's token on /api/shared/ (seeded links have the token
// fake-share-token-<id>). Anyone else's deck is a 404 there, as on the
// server. share sets the viewer's groups and seeds links by deck id.
export function fakeDeckFetch(
  me: Me,
  decks: Deck[],
  frameUrl = demoDeckURL,
  share: { groups?: DeckGroup[]; links?: Record<string, ShareLink[]> } = {},
): typeof fetch {
  const groups = share.groups ?? sampleGroups
  const visibility = new Map<string, Visibility>(
    decks.filter((d) => d.owner).map((d) => [d.id, d.visibility ?? { level: 'private', groups: [] }]),
  )
  const links = new Map<string, (ShareLink & { token: string })[]>(
    Object.entries(share.links ?? {}).map(([id, ls]) => [id, ls.map((l) => ({ ...l, token: `fake-share-token-${l.id}` }))]),
  )
  let nextLink = 100
  const iso = (ms: number) => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z')
  const listed = ({ id, createdAt, expiresAt }: ShareLink): ShareLink => ({ id, createdAt, expiresAt })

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
    if (method === 'GET' && (m = path.match(/^\/api\/decks\/([^/]+)$/))) {
      const deck = decks.find((d) => d.id === decodeURIComponent(m![1]!))
      if (!deck) return fail(404, 'not_found')
      const v = visibility.get(deck.id)
      return reply(200, { ...deck, ...(v ? { visibility: v } : {}), frameUrl })
    }
    if (method === 'GET' && path === '/api/me/groups') return reply(200, { groups })
    if ((m = path.match(/^\/api\/shared\/([^/]+)$/)) && method === 'GET') {
      const token = decodeURIComponent(m[1]!)
      for (const [deckId, ls] of links) {
        const link = ls.find((l) => l.token === token)
        const deck = decks.find((d) => d.id === deckId)
        if (link && deck) {
          const { title, tags, updatedAt } = deck
          return reply(200, { title, tags, updatedAt, expiresAt: link.expiresAt, frameUrl })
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
          const now = Date.now()
          const id = nextLink++
          const token = `fake-share-token-${id}`
          const link = { id, createdAt: iso(now), expiresAt: iso(now + seconds * 1000), token }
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
