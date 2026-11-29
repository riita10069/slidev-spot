import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import AppButton from './AppButton.vue'

const meta = {
  title: 'Atoms/AppButton',
  component: AppButton,
  argTypes: {
    variant: { control: 'inline-radio', options: ['primary', 'secondary', 'danger'] },
    type: { control: 'inline-radio', options: ['button', 'submit'] },
  },
  args: { variant: 'primary', type: 'button' },
  render: (args) => ({
    components: { AppButton },
    setup: () => ({ args, t: useI18n().t }),
    template: `<AppButton v-bind="args">{{ t('code.copy') }}</AppButton>`,
  }),
} satisfies Meta<typeof AppButton>

export default meta
type Story = StoryObj<typeof meta>

export const Primary: Story = {}

export const Secondary: Story = { args: { variant: 'secondary' } }

// The confirm step of a removal.
export const Danger: Story = { args: { variant: 'danger' } }

export const DangerDark: Story = { args: { variant: 'danger' }, globals: { theme: 'dark' } }

// `disabled` falls through to the native <button>.
export const Disabled: Story = {
  render: () => ({
    components: { AppButton },
    setup: () => ({ t: useI18n().t }),
    template: `
      <div style="display: flex; flex-wrap: wrap; gap: var(--space-3)">
        <AppButton variant="primary" disabled>{{ t('code.copy') }}</AppButton>
        <AppButton variant="secondary" disabled>{{ t('code.copy') }}</AppButton>
      </div>`,
  }),
}

export const AllVariants: Story = {
  render: () => ({
    components: { AppButton },
    setup: () => ({ t: useI18n().t }),
    template: `
      <div style="display: grid; grid-template-columns: repeat(2, max-content); gap: var(--space-3)">
        <AppButton variant="primary">{{ t('code.copy') }}</AppButton>
        <AppButton variant="secondary">{{ t('code.copy') }}</AppButton>
        <AppButton variant="primary" disabled>{{ t('code.copy') }}</AppButton>
        <AppButton variant="secondary" disabled>{{ t('code.copy') }}</AppButton>
      </div>`,
  }),
}
