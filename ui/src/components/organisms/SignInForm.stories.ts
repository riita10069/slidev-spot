import type { Meta, StoryObj } from '@storybook/vue3-vite'
import type { MessageKey } from '../../i18n/en'
import { useI18n } from '../../i18n'
import SignInForm from './SignInForm.vue'

// The error is a message key, translated in the story's locale.
const withError = (key: MessageKey | null, pending = false) => () => ({
  components: { SignInForm },
  setup: () => {
    const { t } = useI18n()
    return { error: key && t(key), pending }
  },
  template: `<div style="max-width: 25rem"><SignInForm :error="error" :pending="pending" /></div>`,
})

const meta = {
  title: 'Organisms/SignInForm',
  component: SignInForm,
  render: withError(null),
} satisfies Meta<typeof SignInForm>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Pending: Story = { render: withError(null, true) }

// A failed sign-in has one message, whichever field was wrong.
export const Failed: Story = { name: 'Error', render: withError('signin.error.failed') }

// 429 from the sign-in throttle.
export const Throttled: Story = { render: withError('signin.error.throttled') }

export const DefaultDark: Story = { globals: { theme: 'dark' } }

export const ErrorDark: Story = { render: withError('signin.error.failed'), globals: { theme: 'dark' } }

export const ThrottledJapanese: Story = {
  render: withError('signin.error.throttled'),
  globals: { locale: 'ja' },
}

export const ThrottledJapaneseDark: Story = {
  render: withError('signin.error.throttled'),
  globals: { locale: 'ja', theme: 'dark' },
}
