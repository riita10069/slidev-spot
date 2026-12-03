import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleClients } from '../../test/fake-mcp-api'
import McpClientList from './McpClientList.vue'

const meta = {
  title: 'Organisms/McpClientList',
  component: McpClientList,
  args: { clients: sampleClients, pendingIds: [] },
  render: (args) => ({
    components: { McpClientList },
    setup: () => ({ args }),
    template: `<div style="max-width: 40rem"><McpClientList v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof McpClientList>

export default meta
type Story = StoryObj<typeof meta>

// Press Revoke to see the confirm step.
export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Revoking: Story = { args: { pendingIds: [sampleClients[0]!.id] } }

export const Empty: Story = { args: { clients: [] } }

export const EmptyJapaneseDark: Story = { args: { clients: [] }, globals: { locale: 'ja', theme: 'dark' } }
