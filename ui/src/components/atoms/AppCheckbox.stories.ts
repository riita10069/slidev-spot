import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import AppCheckbox from './AppCheckbox.vue'

const checkbox = (checked: boolean) => () => ({
  components: { AppCheckbox },
  setup: () => ({ t: useI18n().t, checked: ref(checked) }),
  template: `<div style="max-width: 24rem"><AppCheckbox id="story-admin" v-model="checked" :label="t('admin.users.makeAdmin')" /></div>`,
})

const meta = {
  title: 'Atoms/AppCheckbox',
  component: AppCheckbox,
  // The render below sets the label in the story's locale.
  args: { id: 'story-admin', label: '' },
  render: checkbox(false),
} satisfies Meta<typeof AppCheckbox>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Checked: Story = { render: checkbox(true) }

export const CheckedDark: Story = { render: checkbox(true), globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }
