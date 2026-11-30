import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { Deck } from '../../api/client'
import { sampleDecks } from '../../test/fake-deck-api'
import DeckCard from './DeckCard.vue'

function card(deck: Deck, lang = 'en') {
  document.documentElement.lang = lang
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:rest(.*)*', component: { render: () => null } }],
  })
  return mount(DeckCard, { props: { deck }, global: { plugins: [router] } })
}

const deck = sampleDecks[0]!
// The card shows the local date, so the expected text is formatted the same
// way and the test holds in any time zone.
const day = (lang: string) => new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(new Date(deck.updatedAt))

describe('DeckCard', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('links to the deck page with its title, name and updated date', () => {
    const w = card(deck)
    expect(w.get('a.deck-card').attributes('href')).toBe(`/decks/${deck.id}`)
    expect(w.get('.preview .title').text()).toBe(deck.title)
    expect(w.get('.name').text()).toBe(deck.name)
    expect(w.get('time').attributes('datetime')).toBe(deck.updatedAt)
    expect(w.get('time').text()).toBe(`Updated ${day('en')}`)
  })

  it('has no iframe', () => {
    expect(card(deck).find('iframe').exists()).toBe(false)
  })

  it('says when it was updated in Japanese', () => {
    expect(card(deck, 'ja').get('time').text()).toBe(`${day('ja')} に更新`)
  })

  it('shows the raw value of a date it cannot read', () => {
    expect(card({ ...deck, updatedAt: 'soon' }).get('time').text()).toBe('Updated soon')
  })
})
