import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import SegmentedTabs from './SegmentedTabs.vue'

// SegmentedTabs is generic, so the meta is not typed by the component.
const meta = {
  title: 'Molecules/SegmentedTabs',
  render: () => ({
    components: { SegmentedTabs },
    setup: () => {
      const { t } = useI18n()
      const tabs = [
        { value: 'users', label: t('admin.tab.users') },
        { value: 'groups', label: t('admin.tab.groups') },
      ]
      return { t, tabs, tab: ref('users') }
    },
    template: `<SegmentedTabs v-model="tab" :tabs="tabs" :label="t('admin.tabs')" id-prefix="story" />`,
  }),
} satisfies Meta

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }
