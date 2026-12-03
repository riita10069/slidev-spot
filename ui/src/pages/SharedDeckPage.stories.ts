import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import { fakeDeckFetch, sampleDecks, sampleLinks } from '../test/fake-deck-api'
import SharedDeckPage from './SharedDeckPage.vue'

// The fake deck API knows the seeded links by the token fake-share-token-<id>.
const withAPI: Decorator = (story) => {
  window.fetch = fakeDeckFetch(
    { id: 2, username: 'aiko', role: 'user', source: 'local' },
    sampleDecks,
    undefined,
    { links: { [sampleDecks[0]!.id]: sampleLinks } },
  )
  return { components: { story }, template: '<story />' }
}

const meta = {
  title: 'Pages/SharedDeckPage',
  component: SharedDeckPage,
  parameters: { layout: 'fullscreen' },
  decorators: [withAPI],
  args: { token: 'fake-share-token-2' },
} satisfies Meta<typeof SharedDeckPage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// An unknown, expired or revoked link.
export const NotFound: Story = { args: { token: 'gone' } }

export const NotFoundJapanese: Story = { args: { token: 'gone' }, globals: { locale: 'ja' } }
