import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Me } from '../../api/client'
import { fakeDeckFetch, sampleDecks } from '../../test/fake-deck-api'
import DeckDeleteControl from './DeckDeleteControl.vue'

// An in-memory deck API answers, so Delete for good works on the viewer's
// own deck. The open stories press Delete deck first; Pending and Failed
// press Delete for good too, with a DELETE that never answers or fails.
const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }
const deck = sampleDecks[0]!

// parameters.deleteAnswer, when a story sets it, answers every DELETE.
const withAPI: Decorator = (story, context) => {
  const fake = fakeDeckFetch(aiko, sampleDecks)
  const del = context.parameters.deleteAnswer as (() => Promise<Response>) | undefined
  window.fetch = (input, init = {}) => (del && init.method === 'DELETE' ? del() : fake(input, init))
  return { components: { story }, template: '<story />' }
}

const pressOpen = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
  canvasElement.querySelector<HTMLButtonElement>('button.delete-open')?.click()
}

const pressOpenAndConfirm = async (context: { canvasElement: HTMLElement }) => {
  await pressOpen(context)
  context.canvasElement.querySelector<HTMLButtonElement>('button.delete-confirm')?.click()
}

const meta = {
  title: 'Organisms/DeckDeleteControl',
  component: DeckDeleteControl,
  decorators: [withAPI],
  args: { deckId: deck.id, title: deck.title },
} satisfies Meta<typeof DeckDeleteControl>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Open: Story = { play: pressOpen }

export const OpenDark: Story = { play: pressOpen, globals: { theme: 'dark' } }

export const OpenJapanese: Story = {
  args: { deckId: sampleDecks[1]!.id, title: sampleDecks[1]!.title },
  play: pressOpen,
  globals: { locale: 'ja' },
}

// The DELETE never answers: both buttons are disabled and the confirm
// button says it is deleting.
export const Pending: Story = {
  parameters: { deleteAnswer: () => new Promise<Response>(() => {}) },
  play: pressOpenAndConfirm,
}

// The server fails: the dialog stays open with the error, and the buttons
// work again.
export const Failed: Story = {
  parameters: {
    deleteAnswer: async () =>
      new Response(JSON.stringify({ error: { code: 'internal', message: 'Story failure.' } }), {
        status: 500,
        headers: { 'Content-Type': 'application/json' },
      }),
  },
  play: pressOpenAndConfirm,
}

const longJapaneseTitle =
  '二〇二六年度下期の全社営業計画と、各地域の販売店ごとに見直した目標値、それに伴う新しい評価制度と研修の進め方についての説明資料（改訂版・最終確認用）'

export const LongJapaneseTitle: Story = {
  args: { title: longJapaneseTitle },
  play: pressOpen,
  globals: { locale: 'ja' },
}

export const LongJapaneseTitleMobile: Story = {
  args: { title: longJapaneseTitle },
  play: pressOpen,
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}
