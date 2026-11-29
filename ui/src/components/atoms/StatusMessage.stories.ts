import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import StatusMessage from './StatusMessage.vue'

const meta = {
  title: 'Atoms/StatusMessage',
  component: StatusMessage,
  render: () => ({
    components: { StatusMessage },
    setup: () => ({ t: useI18n().t }),
    template: `<div style="max-width: 24rem"><StatusMessage>{{ t('admin.groups.memberAdded', { user: 'aiko', name: 'Design' }) }}</StatusMessage></div>`,
  }),
} satisfies Meta<typeof StatusMessage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Dark: Story = { globals: { theme: 'dark' } }
