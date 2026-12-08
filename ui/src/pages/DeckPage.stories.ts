import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Me } from '../api/client'
import { currentUser } from '../session'
import { fakeDeckFetch, sampleDecks } from '../test/fake-deck-api'
import DeckPage from './DeckPage.vue'

// An in-memory deck API answers; its frame URL is a stand-in deck whose
// slides the arrow keys turn.
const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }
const withAPI: Decorator = (story) => {
  currentUser.value = aiko
  window.fetch = fakeDeckFetch(aiko, sampleDecks)
  return { components: { story }, template: '<story />' }
}

const failing: Decorator = (story) => {
  currentUser.value = aiko
  window.fetch = async () => new Response('{"error":{"code":"internal","message":"x"}}', { status: 500 })
  return { components: { story }, template: '<story />' }
}

const meta = {
  title: 'Pages/DeckPage',
  component: DeckPage,
  parameters: { layout: 'fullscreen' },
  decorators: [withAPI],
  args: { id: sampleDecks[0]!.id },
} satisfies Meta<typeof DeckPage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const JapaneseDark: Story = { args: { id: sampleDecks[1]!.id }, globals: { locale: 'ja', theme: 'dark' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// A deck without tags shows no tag row.
export const NoTags: Story = {
  decorators: [
    (story) => {
      window.fetch = fakeDeckFetch(aiko, [{ ...sampleDecks[0]!, tags: [] }])
      return { components: { story }, template: '<story />' }
    },
  ],
}

// The owner's page scrolled to the views under the version history.
const scrollToStats = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
  for (let i = 0; i < 50 && !canvasElement.querySelector('.deck-stats .total-number'); i++) {
    await new Promise((r) => setTimeout(r, 20))
  }
  canvasElement.querySelector('.deck-stats')?.scrollIntoView()
}

export const Stats: Story = { play: scrollToStats }

export const StatsJapaneseDark: Story = { play: scrollToStats, globals: { locale: 'ja', theme: 'dark' } }

export const StatsMobile: Story = { play: scrollToStats, globals: { viewport: { value: 'mobile1' } } }

// The owner's Share button, pressed: who may see the deck, and its links.
export const ShareOpen: Story = {
  play: async ({ canvasElement }) => {
    for (let i = 0; i < 50 && !canvasElement.querySelector('button.share-open'); i++) {
      await new Promise((r) => setTimeout(r, 20))
    }
    canvasElement.querySelector<HTMLButtonElement>('button.share-open')?.click()
  },
}

// The owner's Delete deck button, pressed: the dialog that asks first,
// naming the deck. Delete for good deletes it in the fake API.
const openDelete = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
  for (let i = 0; i < 50 && !canvasElement.querySelector('button.delete-open'); i++) {
    await new Promise((r) => setTimeout(r, 20))
  }
  canvasElement.querySelector<HTMLButtonElement>('button.delete-open')?.click()
}

export const DeleteOpen: Story = { play: openDelete }

export const DeleteOpenJapaneseDark: Story = { play: openDelete, globals: { locale: 'ja', theme: 'dark' } }

export const DeleteOpenMobile: Story = { play: openDelete, globals: { viewport: { value: 'mobile1' } } }

// A public deck signed out: only the deck, with no user menu, way back,
// Share, Delete deck or tags to Home.
export const SignedOut: Story = {
  decorators: [
    (story) => {
      currentUser.value = null
      return { components: { story }, template: '<story />' }
    },
  ],
}

export const SignedOutJapaneseDark: Story = {
  ...SignedOut,
  globals: { locale: 'ja', theme: 'dark' },
}

// Someone else's deck: no Share or Delete deck button.
export const NotOwner: Story = { args: { id: sampleDecks[2]!.id } }

// An older version of the viewer's own deck: the notice, a link to the
// latest, and Restore this version (which the fake API carries out).
export const OldVersion: Story = { args: { version: '2' } }

export const OldVersionJapaneseDark: Story = { args: { version: '2' }, globals: { locale: 'ja', theme: 'dark' } }

export const OldVersionJapaneseMobile: Story = { args: { version: '2' }, globals: { locale: 'ja', viewport: { value: 'mobile1' } } }

// Someone else's older version: the notice and the link, no restore.
export const OldVersionNotOwner: Story = { args: { id: sampleDecks[2]!.id, version: '1' } }

export const NotFound: Story = { args: { id: 'missing' } }

export const NotFoundJapanese: Story = { args: { id: 'missing' }, globals: { locale: 'ja' } }

export const Failed: Story = { decorators: [failing] }
