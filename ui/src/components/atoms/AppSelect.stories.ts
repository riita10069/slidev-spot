import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import AppSelect from './AppSelect.vue'

const options = ['aiko', 'kenji', 'a-very-long-username-for-the-design-team'].map((u) => ({
  value: u,
  label: u,
}))

const meta = {
  title: 'Atoms/AppSelect',
  component: AppSelect,
  args: { options },
  render: () => ({
    components: { AppSelect },
    setup: () => ({ t: useI18n().t, options }),
    template: `<div style="max-width: 20rem"><AppSelect :options="options" :placeholder="t('admin.groups.pickUser')" aria-label="user" /></div>`,
  }),
} satisfies Meta<typeof AppSelect>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }
