import { flushPromises, mount } from '@vue/test-utils'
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
  return { router, w: mount(DeckCard, { props: { deck }, global: { plugins: [router] } }) }
}

const deck = sampleDecks[0]!
// The card shows the local date, so the expected text is formatted the same
// way and the test holds in any time zone.
const day = (lang: string) => new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(new Date(deck.updatedAt))

describe('DeckCard', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('links to the deck page with its title, and shows the name and updated date', () => {
    const { w } = card(deck)
    const link = w.get('a.deck-link')
    expect(link.attributes('href')).toBe(`/decks/${deck.id}`)
    expect(link.text()).toBe(deck.title)
    expect(w.get('.deck-link .title').text()).toBe(deck.title)
    expect(w.get('.name').text()).toBe(deck.name)
    expect(w.get('time').attributes('datetime')).toBe(deck.updatedAt)
    expect(w.get('time').text()).toBe(`Updated ${day('en')}`)
  })

  it('links each tag to Home filtered by it, beside the deck link and never inside it', () => {
    const { w } = card(sampleDecks[1]!)
    expect(w.findAll('a').map((a) => a.attributes('href'))).toEqual([
      `/decks/${sampleDecks[1]!.id}`,
      '/?tag=%E5%B0%8E%E5%85%A5',
      '/?tag=onboarding',
    ])
    expect(w.findAll('a a')).toHaveLength(0)
    expect(w.get('a.deck-link').find('.tag').exists()).toBe(false)
  })

  it('opens the tag, not the deck, when a tag is clicked', async () => {
    const { w, router } = card(deck)
    await w.get('a.tag').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/?tag=sales')
  })

  it('opens the deck page from its link', async () => {
    const { w, router } = card(deck)
    await w.get('a.deck-link').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe(`/decks/${deck.id}`)
  })

  it('shows a snippet only when there is one', () => {
    expect(card(deck).w.find('.snippet').exists()).toBe(false)
    const snippet = '…まずリポジトリを clone して、make deps を実行します。'
    expect(card({ ...deck, snippet }).w.get('.snippet').text()).toBe(snippet)
  })

  it('shows no tag list for no tags', () => {
    const { w } = card({ ...deck, tags: [] })
    expect(w.find('.tag-list').exists()).toBe(false)
    expect(w.findAll('a')).toHaveLength(1)
  })

  it('has no iframe', () => {
    expect(card(deck).w.find('iframe').exists()).toBe(false)
  })

  it('says when it was updated in Japanese', () => {
    expect(card(deck, 'ja').w.get('time').text()).toBe(`${day('ja')} に更新`)
  })

  it('shows the raw value of a date it cannot read', () => {
    expect(card({ ...deck, updatedAt: 'soon' }).w.get('time').text()).toBe('Updated soon')
  })
})
