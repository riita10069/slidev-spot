import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import FormError from './FormError.vue'

const meta = {
  title: 'Atoms/FormError',
  component: FormError,
  render: () => ({
    components: { FormError },
    setup: () => ({ t: useI18n().t }),
    template: `<div style="max-width: 24rem"><FormError>{{ t('signin.error.throttled') }}</FormError></div>`,
  }),
} satisfies Meta<typeof FormError>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Dark: Story = { globals: { theme: 'dark' } }
