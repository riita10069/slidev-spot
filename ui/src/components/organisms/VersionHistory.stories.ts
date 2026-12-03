import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleVersions } from '../../test/fake-deck-api'
import VersionHistory from './VersionHistory.vue'

const meta = {
  title: 'Organisms/VersionHistory',
  component: VersionHistory,
  args: { deckId: '3f9c2a1b7d4e5a60', versions: sampleVersions, current: 3 },
  render: (args) => ({
    components: { VersionHistory },
    setup: () => ({ args }),
    template: `<div style="max-width: 48rem"><VersionHistory v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof VersionHistory>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

// An older version is on the page.
export const OlderShowing: Story = { args: { current: 2 } }

export const Dark: Story = { globals: { theme: 'dark' } }

export const JapaneseMobile: Story = { globals: { locale: 'ja', viewport: { value: 'mobile1' } } }

// Signed out, the API names no publisher.
export const SignedOut: Story = { args: { versions: sampleVersions.map(({ publishedBy: _, ...v }) => v) } }

export const OneVersion: Story = { args: { versions: [{ ...sampleVersions[2]!, latest: true }], current: 1 } }
