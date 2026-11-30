import { describe, expect, it } from 'vitest'
import type { Deck, Me } from '../api/client'
import { fakeDeckFetch, sampleDecks } from './fake-deck-api'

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
})
