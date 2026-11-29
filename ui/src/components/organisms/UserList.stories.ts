import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { root, ssoUsers, users } from '../../test/admin-fixtures'
import UserList from './UserList.vue'

const meta = {
  title: 'Organisms/UserList',
  component: UserList,
  args: { users, currentUserId: root.id },
  decorators: [() => ({ template: '<div style="max-width: 44rem"><story /></div>' })],
} satisfies Meta<typeof UserList>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

// The only admin's remove is disabled, with the reason under the list.
export const OnlyAdmin: Story = { args: { users: [root, users[0]!] } }

export const OnlyAdminJapaneseDark: Story = {
  args: { users: [root, users[0]!] },
  globals: { locale: 'ja', theme: 'dark' },
}

export const OnlyAdminMobileJapanese: Story = {
  args: { users: [root, users[0]!] },
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}

// A local and an SSO account with the same username, told apart by the tag.
export const WithSSOUsers: Story = { args: { users: ssoUsers } }

export const WithSSOUsersDark: Story = { args: { users: ssoUsers }, globals: { theme: 'dark' } }

export const WithSSOUsersJapanese: Story = { args: { users: ssoUsers }, globals: { locale: 'ja' } }

export const WithSSOUsersMobileJapaneseDark: Story = {
  args: { users: ssoUsers },
  globals: { locale: 'ja', theme: 'dark', viewport: { value: 'mobile1' } },
}
