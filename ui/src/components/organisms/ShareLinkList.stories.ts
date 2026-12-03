import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleLinks } from '../../test/fake-deck-api'
import ShareLinkList from './ShareLinkList.vue'

const meta = {
  title: 'Organisms/ShareLinkList',
  component: ShareLinkList,
  args: { links: sampleLinks, pendingIds: [] },
  render: (args) => ({
    components: { ShareLinkList },
    setup: () => ({ args }),
    template: `<div style="max-width: 36rem"><ShareLinkList v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof ShareLinkList>

export default meta
type Story = StoryObj<typeof meta>

// Press Revoke to see the confirm step.
export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const JapaneseMobile: Story = { globals: { locale: 'ja', viewport: { value: 'mobile1' } } }

export const Revoking: Story = { args: { pendingIds: [2] } }

export const Empty: Story = { args: { links: [] } }
