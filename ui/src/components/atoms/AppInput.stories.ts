import type { Meta, StoryObj } from '@storybook/vue3-vite'
import AppInput from './AppInput.vue'

const meta = {
  title: 'Atoms/AppInput',
  component: AppInput,
  render: (args) => ({
    components: { AppInput },
    setup: () => ({ args }),
    template: `<div style="max-width: 24rem"><AppInput v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof AppInput>

export default meta
type Story = StoryObj<typeof meta>

export const Empty: Story = {}

export const Filled: Story = { args: { modelValue: 'aiko' } }

export const Invalid: Story = { args: { modelValue: 'aiko', 'aria-invalid': 'true' } as never }

export const Disabled: Story = { args: { modelValue: 'aiko', disabled: true } as never }

export const FilledDark: Story = { args: { modelValue: 'aiko' }, globals: { theme: 'dark' } }
