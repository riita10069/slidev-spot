import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Group, User } from '../api/client'
import { currentUser } from '../session'
import { groups, mixedGroups, root, ssoUsers, users } from '../test/admin-fixtures'
import { fakeAdminFetch } from '../test/fake-admin-api'
import AdminPage from './AdminPage.vue'

// The page talks to the API; here an in-memory one answers, so the tabs and
// forms work in the story.
const withAPI =
  (us: User[], gs: Group[]): Decorator =>
  (story) => {
    currentUser.value = root
    window.fetch = fakeAdminFetch(root, us, gs)
    return { components: { story }, template: '<story />' }
  }

const meta = {
  title: 'Pages/AdminPage',
  component: AdminPage,
  parameters: { layout: 'fullscreen' },
  decorators: [withAPI(users, groups)],
} satisfies Meta<typeof AdminPage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const JapaneseMobile: Story = { globals: { locale: 'ja', viewport: { value: 'mobile1' } } }

// A new instance: the bootstrap admin alone, who cannot be removed.
export const OnlyAdmin: Story = { decorators: [withAPI([root], [])] }

// With SSO: SSO accounts beside local ones, and IdP groups (one with a local
// group's name) that cannot be edited.
export const WithSSO: Story = { decorators: [withAPI(ssoUsers, mixedGroups)] }

export const WithSSODark: Story = { decorators: [withAPI(ssoUsers, mixedGroups)], globals: { theme: 'dark' } }

export const WithSSOJapanese: Story = { decorators: [withAPI(ssoUsers, mixedGroups)], globals: { locale: 'ja' } }

export const WithSSOJapaneseDark: Story = {
  decorators: [withAPI(ssoUsers, mixedGroups)],
  globals: { locale: 'ja', theme: 'dark' },
}
