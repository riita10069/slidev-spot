import type { Deck, Me } from '../api/client'

// Decks for the stories, newest first as the API lists them. One title is
// long and one is Japanese, to see that cards wrap instead of overflowing.
export const sampleDecks: Deck[] = [
  {
    id: '3f9c2a1b7d4e5a60',
    name: 'q4-sales-pitch',
    title: 'Q4 proposal for the retail team',
    url: '/decks/3f9c2a1b7d4e5a60',
    updatedAt: '2026-11-30T12:00:00Z',
  },
  {
    id: '8a7b6c5d4e3f2a10',
    name: 'onboarding',
    title: '新しく入った人のための開発環境の作り方と、チームの決まりごと',
    url: '/decks/8a7b6c5d4e3f2a10',
    updatedAt: '2026-11-18T12:00:00Z',
  },
  {
    id: '0123456789abcdef',
    name: 'design-system-review-for-the-whole-product-organisation',
    title: 'A design system review for the whole product organisation, with every component we ship',
    url: '/decks/0123456789abcdef',
    updatedAt: '2026-10-02T12:00:00Z',
  },
]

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
// clicked: the list, one deck with a frame URL, and 404 for any other id.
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
    if (method === 'GET' && (m = path.match(/^\/api\/decks\/([^/]+)$/))) {
      const deck = decks.find((d) => d.id === decodeURIComponent(m![1]!))
      return deck ? reply(200, { ...deck, frameUrl }) : fail(404, 'not_found')
    }
    return fail(404, 'not_found')
  }
}
