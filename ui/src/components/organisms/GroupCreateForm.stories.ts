import type { Meta, StoryObj } from '@storybook/vue3-vite'
import type { MessageKey } from '../../i18n/en'
import { useI18n } from '../../i18n'
import GroupCreateForm from './GroupCreateForm.vue'

// The error is a message key, translated in the story's locale.
const withError = (key: MessageKey | null) => () => ({
  components: { GroupCreateForm },
  setup: () => ({ error: key && useI18n().t(key) }),
  template: `<div style="max-width: 24rem"><GroupCreateForm :error="error" /></div>`,
})

const meta = {
  title: 'Organisms/GroupCreateForm',
  component: GroupCreateForm,
  render: withError(null),
} satisfies Meta<typeof GroupCreateForm>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Taken: Story = { render: withError('admin.error.group_name_taken') }

export const TakenJapaneseDark: Story = {
  render: withError('admin.error.group_name_taken'),
  globals: { locale: 'ja', theme: 'dark' },
}
