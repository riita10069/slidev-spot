import { describe, expect, it } from 'vitest'
import type { CreatedShareLink, Deck, DeckStats, DeckVersion, Me, ShareLink, Visibility } from '../api/client'
import { fakeDeckFetch, noStats, sampleDecks, sampleLinks, sampleStats, sampleVersions } from './fake-deck-api'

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
    expect(link.version).toBe(own.version)
    expect((await create({ expiresIn: 3600, version: 9 })).status).toBe(400)
    const latest = (await (await create({ expiresIn: 3600, version: 'latest' })).json()) as CreatedShareLink
    expect(latest.version).toBe('latest')
    expect(((await (await create({ version: 1 })).json()) as CreatedShareLink).version).toBe(1)
    for (const id of [latest.id, latest.id + 1]) {
      expect((await f(`/api/decks/${own.id}/links/${id}`, { method: 'DELETE' })).status).toBe(204)
    }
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

  it('lists versions, opens one, and rolls the viewer\'s own deck back', async () => {
    const own = sampleDecks[0]!
    const f = fakeDeckFetch(aiko, sampleDecks)
    const versions = async (id: string) =>
      ((await (await f(`/api/decks/${id}/versions`)).json()) as { versions: DeckVersion[] }).versions
    expect(await versions(own.id)).toEqual(sampleVersions)
    const made = await versions(sampleDecks[2]!.id)
    expect(made.map((v) => [v.version, v.latest, v.publishedBy])).toEqual([
      [2, true, 'ben'],
      [1, false, 'ben'],
    ])
    const v2 = (await (await f(`/api/decks/${own.id}/versions/2`)).json()) as Deck
    expect(v2).toMatchObject({ title: sampleVersions[1]!.title, version: 2, latestVersion: 3 })
    expect((await f(`/api/decks/${own.id}/versions/7`)).status).toBe(404)
    const rollback = (id: string, version: unknown) =>
      f(`/api/decks/${id}/rollback`, { method: 'POST', body: JSON.stringify({ version }) })
    expect((await rollback(own.id, 9)).status).toBe(400)
    expect((await rollback(sampleDecks[2]!.id, 1)).status).toBe(404)
    const res = await rollback(own.id, 2)
    expect(res.status).toBe(201)
    expect(await res.json()).toMatchObject({ version: 4, title: sampleVersions[1]!.title })
    const after = await versions(own.id)
    expect(after.map((v) => [v.version, v.latest, v.restoredFrom])).toEqual([
      [4, true, 2],
      [3, false, 1],
      [2, false, undefined],
      [1, false, undefined],
    ])
    expect(((await (await f(`/api/decks/${own.id}`)).json()) as Deck).version).toBe(4)
    // The samples stay as they were, so another fake starts again from them.
    expect(sampleDecks[0]!.version).toBe(3)
    const again = await fakeDeckFetch(aiko, sampleDecks)(`/api/decks/${own.id}/versions`)
    expect(await again.json()).toEqual({ versions: sampleVersions })
  })

  it('gives every deck it answers a new view key, which records one view', async () => {
    const f = fakeDeckFetch(aiko, sampleDecks)
    const key = async (path: string) => ((await (await f(path)).json()) as { viewKey: string }).viewKey
    const record = (body: unknown) => f('/api/views', { method: 'POST', body: JSON.stringify(body) })
    const one = await key(`/api/decks/${sampleDecks[0]!.id}`)
    const two = await key(`/api/decks/${sampleDecks[0]!.id}/versions/2`)
    expect(one).not.toBe(two)
    expect((await record({})).status).toBe(400)
    expect((await record({ key: 'made-up' })).status).toBe(404)
    const res = await record({ key: one })
    expect(res.status).toBe(204)
    expect(await res.text()).toBe('')
    expect((await record({ key: one })).status).toBe(404)
    expect((await record({ key: two })).status).toBe(204)
  })

  it('answers the stats of the viewer\'s own decks only, filtered as asked', async () => {
    const f = fakeDeckFetch(aiko, sampleDecks)
    const stats = async (path: string) => ((await (await f(path)).json()) as DeckStats)
    const own = sampleDecks[0]!.id
    expect(await stats(`/api/decks/${own}/stats?tz=540`)).toEqual(sampleStats)
    // Version 3 of 3 gets half of every count and only its own recent opens,
    // and 4/5 of the counts without the viewer's own, whose opens go.
    const v3 = await stats(`/api/decks/${own}/stats?version=3&tz=0`)
    expect(v3.total).toBe(48)
    expect(v3.recent.map((o) => [o.version, o.openedBy])).toEqual([
      [3, 'ben'],
      [3, undefined],
      [3, 'aiko'],
    ])
    const mine = await stats(`/api/decks/${own}/stats?version=3&excludeOwn=1&tz=0`)
    expect(mine.total).toBe(38)
    expect(mine.recent.map((o) => o.openedBy)).toEqual(['ben', undefined])
    const others = await stats(`/api/decks/${own}/stats?excludeOwn=1&tz=0`)
    expect(others.total).toBe(77)
    expect(others.recent).toEqual(sampleStats.recent.filter((o) => o.openedBy !== 'aiko'))
    expect(others.recent.map((o) => o.version)).toEqual([3, 3, 2, 2])
    expect((await f(`/api/decks/${own}/stats?version=9`)).status).toBe(400)
    expect(await stats(`/api/decks/${sampleDecks[1]!.id}/stats`)).toEqual(noStats)
    expect((await f(`/api/decks/${sampleDecks[2]!.id}/stats`)).status).toBe(404)
    expect((await f('/api/decks/missing/stats')).status).toBe(404)
  })

  it('deletes the viewer\'s own deck with its links, and nobody else\'s', async () => {
    const own = sampleDecks[0]!
    const f = fakeDeckFetch(aiko, sampleDecks, 'about:blank', { links: { [own.id]: sampleLinks } })
    const del = (id: string) => f(`/api/decks/${encodeURIComponent(id)}`, { method: 'DELETE' })
    const ids = async () => ((await (await f('/api/decks')).json()) as { decks: Deck[] }).decks.map((d) => d.id)
    expect((await f('/api/shared/fake-share-token-2')).status).toBe(200)
    const notMine = await del(sampleDecks[2]!.id)
    expect(notMine.status).toBe(404)
    expect(await notMine.json()).toMatchObject({ error: { code: 'not_found' } })
    expect((await del('missing')).status).toBe(404)
    const res = await del(own.id)
    expect(res.status).toBe(204)
    expect(await res.text()).toBe('')
    expect(await ids()).toEqual([sampleDecks[1]!.id, sampleDecks[2]!.id])
    for (const path of ['', '/versions', '/versions/1', '/visibility', '/links', '/stats']) {
      expect((await f(`/api/decks/${own.id}${path}`)).status, path).toBe(404)
    }
    expect((await f('/api/shared/fake-share-token-2')).status).toBe(404)
    expect((await f('/api/shared/fake-share-token-1')).status).toBe(404)
    expect((await f('/api/decks?q=checkout')).status).toBe(200)
    expect(((await (await f('/api/decks?q=checkout')).json()) as { decks: Deck[] }).decks).toEqual([])
    expect((await del(own.id)).status).toBe(404)
    // The samples stay as they were.
    expect(sampleDecks).toHaveLength(3)
  })
})
