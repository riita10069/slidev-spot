import type { Meta, StoryObj } from '@storybook/vue3-vite'
import UserMenu from './UserMenu.vue'

const meta = {
  title: 'Molecules/UserMenu',
  component: UserMenu,
  args: { username: 'aiko', isAdmin: false, pending: false },
} satisfies Meta<typeof UserMenu>

export default meta
type Story = StoryObj<typeof meta>

export const User: Story = {}

// Only admins get the link to the admin screen.
export const Admin: Story = { args: { username: 'admin', isAdmin: true } }

export const SigningOut: Story = { args: { pending: true } }

export const AdminJapanese: Story = { args: { username: 'admin', isAdmin: true }, globals: { locale: 'ja' } }

export const AdminDark: Story = { args: { username: 'admin', isAdmin: true }, globals: { theme: 'dark' } }

// On a phone the links, the user and Sign out wrap onto rows.
export const AdminMobile: Story = {
  args: { username: 'admin', isAdmin: true },
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}
