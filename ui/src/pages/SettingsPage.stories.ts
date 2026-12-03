import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import type { ApiToken, McpClient, Me } from '../api/client'
import { currentUser } from '../session'
import { aiko, root } from '../test/admin-fixtures'
import { fakeMcpFetch, sampleClients } from '../test/fake-mcp-api'
import { fakeTokenFetch, sampleTokens } from '../test/fake-token-api'
import SettingsPage from './SettingsPage.vue'

// The page talks to the API; here an in-memory one answers, so creating and
// revoking tokens and revoking MCP clients work in the story.
const withAPI =
  (me: Me, tokens: ApiToken[], clients: McpClient[] = sampleClients): Decorator =>
  (story) => {
    currentUser.value = me
    window.fetch = fakeMcpFetch(clients, fakeTokenFetch(me, tokens))
    return { components: { story }, template: '<story />' }
  }

const meta = {
  title: 'Pages/SettingsPage',
  component: SettingsPage,
  parameters: { layout: 'fullscreen' },
  decorators: [withAPI(aiko, sampleTokens)],
} satisfies Meta<typeof SettingsPage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const JapaneseMobile: Story = { globals: { locale: 'ja', viewport: { value: 'mobile1' } } }

// The publish lines below the tokens wrap on a phone instead of scrolling.
export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// A first visit: no tokens and no MCP clients yet.
export const NoTokens: Story = { decorators: [withAPI(aiko, [], [])] }

// Tokens, but no MCP client connected yet.
export const NoMcpClients: Story = { decorators: [withAPI(aiko, sampleTokens, [])] }

export const NoMcpClientsJapaneseDark: Story = {
  decorators: [withAPI(aiko, sampleTokens, [])],
  globals: { locale: 'ja', theme: 'dark' },
}

// An admin sees the Admin link beside Settings.
export const Admin: Story = { decorators: [withAPI(root, sampleTokens)] }
