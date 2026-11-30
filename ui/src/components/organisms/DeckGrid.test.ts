import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { Deck } from '../../api/client'
import { sampleDecks } from '../../test/fake-deck-api'
import DeckGrid from './DeckGrid.vue'

function grid(decks: Deck[]) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:rest(.*)*', component: { render: () => null } }],
  })
  return mount(DeckGrid, { props: { decks }, global: { plugins: [router] } })
}

describe('DeckGrid', () => {
  it('shows one card per deck, the newest first, without iframes', () => {
    const w = grid([sampleDecks[2]!, sampleDecks[0]!, sampleDecks[1]!])
    expect(w.findAll('li a.deck-card').map((a) => a.attributes('href'))).toEqual(
      sampleDecks.map((d) => `/decks/${d.id}`),
    )
    expect(w.find('iframe').exists()).toBe(false)
  })

  it('keeps the given order for decks updated in the same second', () => {
    const at = '2026-11-30T09:12:00Z'
    const same = sampleDecks.map((d) => ({ ...d, updatedAt: at })).reverse()
    expect(grid(same).findAll('a.deck-card').map((a) => a.attributes('href'))).toEqual(
      same.map((d) => `/decks/${d.id}`),
    )
  })

  it('shows nothing for no decks', () => {
    expect(grid([]).findAll('li')).toHaveLength(0)
  })
})
