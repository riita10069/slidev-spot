import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { groups, users } from '../../test/admin-fixtures'
import GroupList from './GroupList.vue'

const meta = {
  title: 'Organisms/GroupList',
  component: GroupList,
  args: { groups, users },
} satisfies Meta<typeof GroupList>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const JapaneseMobile: Story = { globals: { locale: 'ja', viewport: { value: 'mobile1' } } }

export const Empty: Story = { args: { groups: [] } }

export const EmptyDark: Story = { args: { groups: [] }, globals: { theme: 'dark' } }
