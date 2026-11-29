import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Me } from '../api/client'
import { currentUser } from '../session'
import HomePage from './HomePage.vue'

// The router guard fills currentUser from /api/me in the app; here the
// story sets it.
const as =
  (user: Me | null): Decorator =>
  (story) => {
    currentUser.value = user
    return { components: { story }, template: '<story />' }
  }

const aiko: Me = { id: 2, username: 'aiko', role: 'user', source: 'local' }
const admin: Me = { id: 1, username: 'admin', role: 'admin', source: 'local' }

const meta = {
  title: 'Pages/HomePage',
  component: HomePage,
  parameters: { layout: 'fullscreen' },
  decorators: [as(aiko)],
} satisfies Meta<typeof HomePage>

export default meta
type Story = StoryObj<typeof meta>

// With no decks the home page shows the empty state.
export const Empty: Story = {}

export const EmptyJapanese: Story = { globals: { locale: 'ja' } }

export const EmptyDark: Story = { globals: { theme: 'dark' } }

export const EmptyMobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// Admins also get the link to the admin screen.
export const Admin: Story = { decorators: [as(admin)] }

export const AdminJapaneseDark: Story = { decorators: [as(admin)], globals: { locale: 'ja', theme: 'dark' } }

export const AdminJapaneseMobile: Story = {
  decorators: [as(admin)],
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}
