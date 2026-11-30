import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleDecks } from '../../test/fake-deck-api'
import DeckGrid from './DeckGrid.vue'

const meta = {
  title: 'Organisms/DeckGrid',
  component: DeckGrid,
  args: { decks: sampleDecks },
} satisfies Meta<typeof DeckGrid>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const One: Story = { args: { decks: sampleDecks.slice(0, 1) } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }
