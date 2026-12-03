import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Me } from '../../api/client'
import { fakeDeckFetch, noStats, sampleDecks, sampleStats, sampleVersions } from '../../test/fake-deck-api'
import DeckStats from './DeckStats.vue'

// An in-memory deck API answers, so choosing a version or leaving out the
// viewer's own views asks again and the numbers change.
const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }
const deck = sampleDecks[0]!
const withAPI: Decorator = (story) => {
  window.fetch = fakeDeckFetch(aiko, sampleDecks, undefined, { stats: { [deck.id]: sampleStats } })
  return { components: { story }, template: '<story />' }
}

const answering =
  (fetcher: typeof fetch): Decorator =>
  (story) => {
    window.fetch = fetcher
    return { components: { story }, template: '<story />' }
  }

const meta = {
  title: 'Organisms/DeckStats',
  component: DeckStats,
  decorators: [withAPI],
  args: { deckId: deck.id, versions: sampleVersions },
  render: (args) => ({
    components: { DeckStats },
    setup: () => ({ args }),
    template: `<div style="max-width: 60rem"><DeckStats v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof DeckStats>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDarkMobile: Story = { globals: { locale: 'ja', theme: 'dark', viewport: { value: 'mobile1' } } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// Nobody opened the deck yet.
export const Empty: Story = {
  decorators: [answering(async () => new Response(JSON.stringify(noStats), { status: 200 }))],
}

export const EmptyJapanese: Story = { ...Empty, globals: { locale: 'ja' } }

// The answer never comes.
export const Loading: Story = { decorators: [answering(() => new Promise<Response>(() => {}))] }

// The API fails; Try again asks again (and fails again).
export const Failed: Story = {
  decorators: [
    answering(async () => new Response('{"error":{"code":"internal","message":"x"}}', { status: 500 })),
  ],
}

export const FailedJapaneseDark: Story = { ...Failed, globals: { locale: 'ja', theme: 'dark' } }

// The version list did not load: only All versions to choose.
export const NoVersions: Story = { args: { versions: [] } }
