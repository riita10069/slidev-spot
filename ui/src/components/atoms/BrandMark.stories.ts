import type { Meta, StoryObj } from '@storybook/vue3-vite'
import BrandMark from './BrandMark.vue'

const meta = {
  title: 'Atoms/BrandMark',
  component: BrandMark,
  argTypes: { size: { control: { type: 'range', min: 16, max: 128, step: 4 } } },
  args: { size: 32 },
} satisfies Meta<typeof BrandMark>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Large: Story = { args: { size: 96 } }
