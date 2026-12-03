import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import { useRouter } from 'vue-router'
import type { Deck, Me } from '../api/client'
import { currentUser } from '../session'
import { fakeDeckFetch, sampleDecks } from '../test/fake-deck-api'
import HomePage from './HomePage.vue'

// The router guard fills currentUser from /api/me in the app; here the
// story sets it, and an in-memory deck API answers the list.
const as =
  (user: Me, decks: Deck[] = []): Decorator =>
  (story) => {
    currentUser.value = user
    window.fetch = fakeDeckFetch(user, decks)
    return { components: { story }, template: '<story />' }
  }

// A list that never answers, to see the placeholder.
const loading: Decorator = (story) => {
  currentUser.value = aiko
  window.fetch = () => new Promise<Response>(() => {})
  return { components: { story }, template: '<story />' }
}

// A list that fails, to see the retry.
const failing: Decorator = (story) => {
  currentUser.value = aiko
  window.fetch = async () => new Response('{"error":{"code":"internal","message":"x"}}', { status: 500 })
  return { components: { story }, template: '<story />' }
}

// Opens Home at an address with a query (a tag link, a search), before the
// page loads.
const at =
  (query: Record<string, string>): Decorator =>
  (story) => ({
    components: { story },
    setup: () => {
      void useRouter().replace({ path: '/', query })
    },
    template: '<story />',
  })

const tagged = at({ tag: 'sales' })
const searching = at({ q: 'retail' })
const nothingFound = at({ q: 'quarterly roadmap' })

const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }
const admin: Me = { id: 1, username: 'admin', role: 'admin', source: 'local' }

const meta = {
  title: 'Pages/HomePage',
  component: HomePage,
  parameters: { layout: 'fullscreen' },
  decorators: [as(aiko, sampleDecks)],
} satisfies Meta<typeof HomePage>

export default meta
type Story = StoryObj<typeof meta>

export const Decks: Story = {}

export const DecksJapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

// What a tag link opens: only the decks with that tag.
export const Tagged: Story = { decorators: [tagged] }

export const TaggedJapaneseDark: Story = { decorators: [tagged], globals: { locale: 'ja', theme: 'dark' } }

// Words in the box: the hits in the server's order, each with a snippet.
export const Searching: Story = { decorators: [searching] }

export const SearchingJapaneseDark: Story = {
  decorators: [at({ q: 'リポジトリ' })],
  globals: { locale: 'ja', theme: 'dark' },
}

export const SearchingMobile: Story = { decorators: [searching], globals: { viewport: { value: 'mobile1' } } }

// A search within a tag.
export const TaggedSearch: Story = { decorators: [at({ tag: 'sales', q: 'design' })] }

// No hits: the same answer whether or not some deck the user cannot see
// would match.
export const NotFound: Story = { decorators: [nothingFound] }

export const NotFoundJapaneseDark: Story = { decorators: [nothingFound], globals: { locale: 'ja', theme: 'dark' } }

export const DecksMobile: Story = { globals: { viewport: { value: 'mobile1' } } }

export const Loading: Story = { decorators: [loading] }

export const Failed: Story = { decorators: [failing] }

// With no decks the home page shows the empty state.
export const Empty: Story = { decorators: [as(aiko)] }

export const EmptyJapanese: Story = { decorators: [as(aiko)], globals: { locale: 'ja' } }

export const EmptyDark: Story = { decorators: [as(aiko)], globals: { theme: 'dark' } }

export const EmptyJapaneseDark: Story = { decorators: [as(aiko)], globals: { locale: 'ja', theme: 'dark' } }

export const EmptyMobile: Story = { decorators: [as(aiko)], globals: { viewport: { value: 'mobile1' } } }

export const EmptyJapaneseMobile: Story = {
  decorators: [as(aiko)],
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}

// Admins also get the link to the admin screen.
export const Admin: Story = { decorators: [as(admin)] }

export const AdminJapaneseDark: Story = { decorators: [as(admin)], globals: { locale: 'ja', theme: 'dark' } }

export const AdminJapaneseMobile: Story = {
  decorators: [as(admin)],
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}
