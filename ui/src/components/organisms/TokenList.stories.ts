import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleTokens } from '../../test/fake-token-api'
import TokenList from './TokenList.vue'

const meta = {
  title: 'Organisms/TokenList',
  component: TokenList,
  args: { tokens: sampleTokens, pendingIds: [] },
  render: (args) => ({
    components: { TokenList },
    setup: () => ({ args }),
    template: `<div style="max-width: 40rem"><TokenList v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof TokenList>

export default meta
type Story = StoryObj<typeof meta>

// Press Revoke to see the confirm step.
export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Revoking: Story = { args: { pendingIds: [3] } }

export const Empty: Story = { args: { tokens: [] } }

export const EmptyJapaneseDark: Story = { args: { tokens: [] }, globals: { locale: 'ja', theme: 'dark' } }
