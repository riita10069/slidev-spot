import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Me } from '../../api/client'
import { fakeDeckFetch, sampleDecks, sampleLinks } from '../../test/fake-deck-api'
import ShareControl from './ShareControl.vue'

// An in-memory deck API answers: saving, creating, copying and revoking
// work. The open stories press Share first.
const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }
const deck = sampleDecks[0]!
const withAPI: Decorator = (story) => {
  window.fetch = fakeDeckFetch(aiko, sampleDecks, undefined, { links: { [deck.id]: sampleLinks } })
  return { components: { story }, template: '<story />' }
}

const pressShare = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
  canvasElement.querySelector<HTMLButtonElement>('button.share-open')?.click()
}

const meta = {
  title: 'Organisms/ShareControl',
  component: ShareControl,
  decorators: [withAPI],
  args: { deckId: deck.id, visibility: deck.visibility, version: deck.version },
} satisfies Meta<typeof ShareControl>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Open: Story = { play: pressShare }

export const OpenDark: Story = { play: pressShare, globals: { theme: 'dark' } }

export const OpenJapanese: Story = { play: pressShare, globals: { locale: 'ja' } }

export const OpenJapaneseMobileDark: Story = {
  play: pressShare,
  globals: { locale: 'ja', theme: 'dark', viewport: { value: 'mobile1' } },
}

// Shared with a group, and no links yet.
export const OpenGroups: Story = {
  args: { deckId: sampleDecks[1]!.id, visibility: sampleDecks[1]!.visibility, version: sampleDecks[1]!.version },
  play: pressShare,
}

// Opened on an older version: the link may show it, or always the latest.
export const OpenOlderVersion: Story = {
  args: { version: 2, latestVersion: deck.version },
  play: pressShare,
}

export const OpenOlderVersionJapaneseMobile: Story = {
  args: { version: 2, latestVersion: deck.version },
  play: pressShare,
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}
