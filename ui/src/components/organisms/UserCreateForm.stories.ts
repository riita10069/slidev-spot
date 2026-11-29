import type { Meta, StoryObj } from '@storybook/vue3-vite'
import type { MessageKey } from '../../i18n/en'
import { useI18n } from '../../i18n'
import UserCreateForm from './UserCreateForm.vue'

// The error is a message key, translated in the story's locale.
const withError = (key: MessageKey | null, pending = false) => () => ({
  components: { UserCreateForm },
  setup: () => ({ error: key && useI18n().t(key), pending }),
  template: `<div style="max-width: 24rem"><UserCreateForm :error="error" :pending="pending" /></div>`,
})

const meta = {
  title: 'Organisms/UserCreateForm',
  component: UserCreateForm,
  render: withError(null),
} satisfies Meta<typeof UserCreateForm>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Pending: Story = { render: withError(null, true) }

export const Taken: Story = { render: withError('admin.error.username_taken') }

export const InvalidUsernameJapaneseDark: Story = {
  render: withError('admin.error.invalid_username'),
  globals: { locale: 'ja', theme: 'dark' },
}
