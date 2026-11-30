import type { Meta, StoryObj } from '@storybook/vue3-vite'
import PublishCommands from './PublishCommands.vue'

const meta = {
  title: 'Molecules/PublishCommands',
  component: PublishCommands,
  args: { origin: 'https://spot.example.com' },
  decorators: [() => ({ template: '<div style="max-width: 52rem"><story /></div>' })],
} satisfies Meta<typeof PublishCommands>

export default meta
type Story = StoryObj<typeof meta>

// Without a token the second line has a placeholder.
export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

// Right after a token was created, the line carries it.
export const WithToken: Story = { args: { token: 'ssp_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ' } }

export const LongOrigin: Story = { args: { origin: 'https://slides.platform-engineering.internal.example.com:8443' } }

// Below 40rem the lines wrap instead of scrolling, so the address and the
// token are seen whole.
export const Mobile: Story = {
  args: { token: 'ssp_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ' },
  globals: { viewport: { value: 'mobile1' } },
}
