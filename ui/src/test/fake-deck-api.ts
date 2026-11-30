import type { Deck, Me } from '../api/client'

// Decks for the stories, newest first as the API lists them. One title is
// long and one is Japanese, to see that cards wrap instead of overflowing;
// two share the tag sales.
export const sampleDecks: Deck[] = [
  {
    id: '3f9c2a1b7d4e5a60',
    name: 'q4-sales-pitch',
    title: 'Q4 proposal for the retail team',
    tags: ['sales', 'q4'],
    url: '/decks/3f9c2a1b7d4e5a60',
    updatedAt: '2026-11-30T12:00:00Z',
  },
  {
    id: '8a7b6c5d4e3f2a10',
    name: 'onboarding',
    title: '新しく入った人のための開発環境の作り方と、チームの決まりごと',
    tags: ['導入', 'onboarding'],
    url: '/decks/8a7b6c5d4e3f2a10',
    updatedAt: '2026-11-18T12:00:00Z',
  },
  {
    id: '0123456789abcdef',
    name: 'design-system-review-for-the-whole-product-organisation',
    title: 'A design system review for the whole product organisation, with every component we ship',
    tags: ['design', 'sales'],
    url: '/decks/0123456789abcdef',
    updatedAt: '2026-10-02T12:00:00Z',
  },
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

// fakeDeckFetch is an in-memory deck API for stories that should work when
// clicked: the list, a search with ?q= and ?tag=, one deck with a frame
// URL, and 404 for any other id.
export function fakeDeckFetch(me: Me, decks: Deck[], frameUrl = demoDeckURL): typeof fetch {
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
      return deck ? reply(200, { ...deck, frameUrl }) : fail(404, 'not_found')
    }
    return fail(404, 'not_found')
  }
}
