import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { groups, idpGroup, mixedGroups, ssoUsers, users } from '../../test/admin-fixtures'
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

// A group from the identity provider: a badge and a hint, and no controls.
export const FromIdP: Story = { args: { group: idpGroup, users: ssoUsers } }

export const FromIdPDark: Story = { args: { group: idpGroup, users: ssoUsers }, globals: { theme: 'dark' } }

export const FromIdPJapanese: Story = { args: { group: idpGroup, users: ssoUsers }, globals: { locale: 'ja' } }

export const FromIdPJapaneseDark: Story = {
  args: { group: idpGroup, users: ssoUsers },
  globals: { locale: 'ja', theme: 'dark' },
}

// A local group's picker lists SSO accounts too, labelled as such.
export const LocalWithSSOUsers: Story = { args: { group: mixedGroups[0]!, users: ssoUsers } }
