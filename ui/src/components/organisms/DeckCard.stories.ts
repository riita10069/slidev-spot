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

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { args: { deck: sampleDecks[1]! }, globals: { locale: 'ja' } }

// A long title is cut after three lines in the preview and wraps below it.
export const LongTitle: Story = { args: { deck: sampleDecks[2]! } }

export const LongTitleJapaneseDark: Story = { args: { deck: sampleDecks[2]! }, globals: { locale: 'ja', theme: 'dark' } }
