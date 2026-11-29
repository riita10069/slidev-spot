import type { Meta, StoryObj } from '@storybook/vue3-vite'
import HomePage from './HomePage.vue'

const meta = {
  title: 'Pages/HomePage',
  component: HomePage,
  parameters: { layout: 'fullscreen' },
} satisfies Meta<typeof HomePage>

export default meta
type Story = StoryObj<typeof meta>

// With no decks the home page shows the empty state.
export const Empty: Story = {}

export const EmptyJapanese: Story = { globals: { locale: 'ja' } }

export const EmptyDark: Story = { globals: { theme: 'dark' } }

export const EmptyMobile: Story = { globals: { viewport: { value: 'mobile1' } } }
