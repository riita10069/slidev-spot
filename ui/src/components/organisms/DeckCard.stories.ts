import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleDecks } from '../../test/fake-deck-api'
import DeckCard from './DeckCard.vue'

const meta = {
  title: 'Organisms/DeckCard',
  component: DeckCard,
  args: { deck: sampleDecks[0]! },
  render: (args) => ({
    components: { DeckCard },
    setup: () => ({ args }),
    template: `<div style="max-width: 22rem"><DeckCard v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof DeckCard>

export default meta
type Story = StoryObj<typeof meta>

const japaneseSnippet = '# 開発環境\nまずリポジトリを clone して、make deps を実行します。困ったらチャンネルで聞いてください。'
const longSnippet =
  '…every component we ship: buttons, inputs, cards, dialogs and the colour tokens behind them, reviewed one by one with the teams that own them, so that each product looks and feels the same from the first screen to the last one…'

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { args: { deck: sampleDecks[1]! }, globals: { locale: 'ja' } }

export const NoTags: Story = { args: { deck: { ...sampleDecks[0]!, tags: [] } } }

// A search result: the snippet is cut after three lines.
export const JapaneseSnippet: Story = {
  args: { deck: { ...sampleDecks[1]!, snippet: japaneseSnippet } },
  globals: { locale: 'ja' },
}

export const JapaneseSnippetDark: Story = {
  args: { deck: { ...sampleDecks[1]!, snippet: japaneseSnippet } },
  globals: { locale: 'ja', theme: 'dark' },
}

export const LongSnippet: Story = { args: { deck: { ...sampleDecks[2]!, snippet: longSnippet } } }

export const LongSnippetDark: Story = {
  args: { deck: { ...sampleDecks[2]!, snippet: longSnippet } },
  globals: { theme: 'dark' },
}

// A long title is cut after three lines in the preview and wraps below it.
export const LongTitle: Story = { args: { deck: sampleDecks[2]! } }

export const LongTitleJapaneseDark: Story = { args: { deck: sampleDecks[2]! }, globals: { locale: 'ja', theme: 'dark' } }
