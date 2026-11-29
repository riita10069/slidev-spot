import type { Meta, StoryObj } from '@storybook/vue3-vite'
import CodeSnippet from './CodeSnippet.vue'

const meta = {
  title: 'Atoms/CodeSnippet',
  component: CodeSnippet,
  args: { code: 'npx slidev-spot publish' },
  decorators: [() => ({ template: '<div style="max-width: 30rem"><story /></div>' })],
} satisfies Meta<typeof CodeSnippet>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const LongCommand: Story = {
  args: { code: 'npx slidev-spot publish ./decks/2026-q4-review --prebuilt ./decks/2026-q4-review/dist' },
}

// Below 40rem the command and the button stack.
export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }
