import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { demoDeckURL } from '../../test/fake-deck-api'
import DeckFrame from './DeckFrame.vue'

// The frame holds a stand-in deck whose slides the arrow keys turn; focus
// moves into it on load.
const meta = {
  title: 'Organisms/DeckFrame',
  component: DeckFrame,
  args: { src: demoDeckURL, title: 'Q4 proposal for the retail team' },
} satisfies Meta<typeof DeckFrame>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }
