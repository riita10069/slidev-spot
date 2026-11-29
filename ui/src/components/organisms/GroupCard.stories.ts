import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { groups, users } from '../../test/admin-fixtures'
import GroupCard from './GroupCard.vue'

const meta = {
  title: 'Organisms/GroupCard',
  component: GroupCard,
  args: { group: groups[0]!, users },
  decorators: [() => ({ template: '<div style="max-width: 24rem"><story /></div>' })],
} satisfies Meta<typeof GroupCard>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const NoMembersJapanese: Story = { args: { group: groups[2]! }, globals: { locale: 'ja' } }

// With everyone in the group, there is no one left to pick.
export const EveryoneIn: Story = { args: { group: { ...groups[0]!, members: users } } }
