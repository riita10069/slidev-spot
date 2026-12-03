import { describe, expect, it } from 'vitest'
import type { CreatedShareLink, Deck, Me, ShareLink, Visibility } from '../api/client'
import { fakeDeckFetch, sampleDecks, sampleLinks } from './fake-deck-api'

const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }

async function found(path: string) {
  const res = await fakeDeckFetch(aiko, sampleDecks)(path)
  return ((await res.json()) as { decks: Deck[] }).decks
}

// The stories search through this fake, so it should answer like the API.
describe('fakeDeckFetch', () => {
  it('filters by tag', async () => {
    expect((await found('/api/decks?tag=sales')).map((d) => d.name)).toEqual([
      'q4-sales-pitch',
      'design-system-review-for-the-whole-product-organisation',
    ])
    expect((await found('/api/decks?tag=%E5%B0%8E%E5%85%A5')).map((d) => d.name)).toEqual(['onboarding'])
    expect(await found('/api/decks?tag=nothing')).toEqual([])
  })

  it('finds every word in the title, text or tags, with a snippet', async () => {
    const [hit, ...rest] = await found('/api/decks?q=%E9%96%8B%E7%99%BA+clone')
    expect(rest).toEqual([])
    expect(hit!.name).toBe('onboarding')
    expect(hit!.snippet).toContain('clone')
    expect((await found('/api/decks?q=checkout&tag=sales')).map((d) => d.name)).toEqual(['q4-sales-pitch'])
    expect(await found('/api/decks?q=checkout&tag=design')).toEqual([])
  })

  it('keeps the visibility of the viewer\'s own decks with the server\'s rules', async () => {
    const f = fakeDeckFetch(aiko, sampleDecks)
    const put = (id: string, body: unknown) => f(`/api/decks/${id}/visibility`, { method: 'PUT', body: JSON.stringify(body) })
    const own = sampleDecks[0]!.id
    expect((await put(own, { level: 'groups', groups: [] })).status).toBe(400)
    expect((await put(own, { level: 'groups', groups: [99] })).status).toBe(400)
    expect((await put(own, { level: 'public', groups: [1] })).status).toBe(400)
    expect((await put(sampleDecks[2]!.id, { level: 'public', groups: [] })).status).toBe(404)
    const saved = (await (await put(own, { level: 'groups', groups: [1] })).json()) as Visibility
    expect(saved).toEqual({ level: 'groups', groups: [{ id: 1, name: 'Sales', source: 'local' }] })
    expect(await (await f(`/api/decks/${own}/visibility`)).json()).toEqual(saved)
    expect(((await (await f(`/api/decks/${own}`)).json()) as Deck).visibility).toEqual(saved)
  })

  it('makes, lists, opens and revokes share links', async () => {
    const own = sampleDecks[0]!
    const f = fakeDeckFetch(aiko, sampleDecks, 'about:blank', { links: { [own.id]: sampleLinks } })
    const create = (body: unknown) => f(`/api/decks/${own.id}/links`, { method: 'POST', body: JSON.stringify(body) })
    expect((await create({ expiresIn: 60 })).status).toBe(400)
    const res = await create({ expiresIn: 3600 })
    expect(res.status).toBe(201)
    const link = (await res.json()) as CreatedShareLink
    expect(Date.parse(link.expiresAt) - Date.parse(link.createdAt)).toBe(3600_000)
    const listed = async () => ((await (await f(`/api/decks/${own.id}/links`)).json()) as { links: ShareLink[] }).links
    expect((await listed()).map((l) => l.id)).toEqual([link.id, 2, 1])
    const token = link.url.slice(link.url.indexOf('/s/') + 3)
    expect(await (await f(`/api/shared/${token}`)).json()).toMatchObject({ title: own.title, frameUrl: 'about:blank' })
    expect((await f(`/api/decks/${own.id}/links/${link.id}`, { method: 'DELETE' })).status).toBe(204)
    expect((await f(`/api/shared/${token}`)).status).toBe(404)
    expect((await f('/api/shared/fake-share-token-2')).status).toBe(200)
    expect((await listed()).map((l) => l.id)).toEqual([2, 1])
    expect((await f(`/api/decks/${sampleDecks[2]!.id}/links`)).status).toBe(404)
  })
})
