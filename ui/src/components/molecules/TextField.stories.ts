import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import TextField from './TextField.vue'

const meta = {
  title: 'Molecules/TextField',
  component: TextField,
  args: { id: 'story-field', label: '' },
  render: (args) => ({
    components: { TextField },
    setup: () => ({ args, t: useI18n().t }),
    template: `<div style="max-width: 24rem"><TextField v-bind="args" :label="t('signin.username')" autocomplete="username" /></div>`,
  }),
} satisfies Meta<typeof TextField>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Japanese: Story = { globals: { locale: 'ja' } }

export const Dark: Story = { args: { modelValue: 'aiko' }, globals: { theme: 'dark' } }
