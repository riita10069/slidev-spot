import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { Deck } from '../../api/client'
import { sampleDecks } from '../../test/fake-deck-api'
import DeckGrid from './DeckGrid.vue'

function grid(decks: Deck[]) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:rest(.*)*', component: { render: () => null } }],
  })
  return mount(DeckGrid, { props: { decks }, attachTo: document.body, global: { plugins: [router] } })
}

type Grid = { focusFirst(): boolean }

describe('DeckGrid', () => {
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('shows one card per deck in the given order, without iframes', () => {
    // Not newest first: the server orders search results by how well they match.
    const decks = [sampleDecks[2]!, sampleDecks[0]!, sampleDecks[1]!]
    const w = grid(decks)
    expect(w.findAll('li a.deck-link').map((a) => a.attributes('href'))).toEqual(decks.map((d) => `/decks/${d.id}`))
    expect(w.find('iframe').exists()).toBe(false)
  })

  it('focuses the first card link', () => {
    const w = grid(sampleDecks)
    expect((w.vm as unknown as Grid).focusFirst()).toBe(true)
    expect(document.activeElement).toBe(w.get('a.deck-link').element)
  })

  it('shows nothing for no decks, and has nothing to focus', () => {
    const w = grid([])
    expect(w.findAll('li')).toHaveLength(0)
    expect((w.vm as unknown as Grid).focusFirst()).toBe(false)
  })
})
