import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { ref } from 'vue'
import SearchField from './SearchField.vue'

const meta = {
  title: 'Molecules/SearchField',
  component: SearchField,
  args: { modelValue: '' },
  render: (args) => ({
    components: { SearchField },
    setup: () => {
      const query = ref(args.modelValue ?? '')
      return { query }
    },
    template: `<div style="max-width: 40rem"><SearchField v-model="query" /></div>`,
  }),
} satisfies Meta<typeof SearchField>

export default meta
type Story = StoryObj<typeof meta>

export const Empty: Story = {}

export const EmptyDark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

// With text the clear button shows.
export const Filled: Story = { args: { modelValue: 'retail proposal' } }

export const FilledJapaneseDark: Story = { args: { modelValue: '開発環境' }, globals: { locale: 'ja', theme: 'dark' } }
