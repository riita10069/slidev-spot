import type { Meta, StoryObj } from '@storybook/vue3-vite'
import CodeSnippet from './CodeSnippet.vue'

const meta = {
  title: 'Atoms/CodeSnippet',
  component: CodeSnippet,
  args: { code: 'tar -czf dist.tgz -C dist .' },
  decorators: [() => ({ template: '<div style="max-width: 30rem"><story /></div>' })],
} satisfies Meta<typeof CodeSnippet>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const LongCommand: Story = {
  args: { code: 'curl -H "Authorization: Bearer $TOKEN" -F name=2026-q4-review -F slides=@slides.md -F dist=@dist.tgz https://spot.example.com/api/decks' },
}

// Below 40rem the command and the button stack.
export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }
