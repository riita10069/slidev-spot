import type { Meta, StoryObj } from '@storybook/vue3-vite'
import ConfirmButton from './ConfirmButton.vue'

const meta = {
  title: 'Molecules/ConfirmButton',
  component: ConfirmButton,
  args: { label: 'Remove aiko', disabled: false, pending: false },
} satisfies Meta<typeof ConfirmButton>

export default meta
type Story = StoryObj<typeof meta>

// Press it to see the confirm step.
export const Default: Story = {}

export const Disabled: Story = { args: { disabled: true } }

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { args: { label: 'aiko を削除' }, globals: { locale: 'ja' } }
