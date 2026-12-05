import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { Group, KpiWeek, User } from '../api/client'
import { currentUser } from '../session'
import { emptyKpiWeeks, groups, kpiWeeks, mixedGroups, root, ssoUsers, users } from '../test/admin-fixtures'
import { fakeAdminFetch } from '../test/fake-admin-api'
import AdminPage from './AdminPage.vue'

// The page talks to the API; here an in-memory one answers, so the tabs and
// forms work in the story.
const withAPI =
  (us: User[], gs: Group[], kpis: KpiWeek[] = kpiWeeks): Decorator =>
  (story) => {
    currentUser.value = root
    window.fetch = fakeAdminFetch(root, us, gs, kpis)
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

// The usage tab, opened by clicking it as an admin would.
const openUsage = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
  const tab = await waitFor(() => {
    const el = canvasElement.querySelector<HTMLElement>('#admin-tab-kpis')
    if (!el) throw new Error('no usage tab yet')
    return el
  })
  tab.click()
}

async function waitFor<T>(get: () => T, tries = 50): Promise<T> {
  for (let i = 0; ; i++) {
    try {
      return get()
    } catch (err) {
      if (i >= tries) throw err
      await new Promise((r) => setTimeout(r, 20))
    }
  }
}

export const Usage: Story = { play: openUsage }

export const UsageDark: Story = { play: openUsage, globals: { theme: 'dark' } }

export const UsageJapanese: Story = { play: openUsage, globals: { locale: 'ja' } }

export const UsageJapaneseDarkMobile: Story = {
  play: openUsage,
  globals: { locale: 'ja', theme: 'dark', viewport: { value: 'mobile1' } },
}

// A new instance: nothing counted yet.
export const UsageEmpty: Story = { play: openUsage, decorators: [withAPI(users, groups, emptyKpiWeeks)] }

// The usage does not load; Try again asks again (and fails again).
export const UsageFailed: Story = {
  play: openUsage,
  decorators: [
    (story) => {
      const answer = window.fetch
      window.fetch = async (input, init) =>
        String(input).startsWith('/api/admin/kpis')
          ? new Response('{"error":{"code":"internal","message":"x"}}', { status: 500 })
          : answer(input, init)
      return { components: { story }, template: '<story />' }
    },
  ],
}
