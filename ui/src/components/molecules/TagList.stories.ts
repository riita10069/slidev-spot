import type { Meta, StoryObj } from '@storybook/vue3-vite'
import TagList from './TagList.vue'

const meta = {
  title: 'Molecules/TagList',
  component: TagList,
  args: { tags: ['sales', '導入', 'q4'] },
  render: (args) => ({
    components: { TagList },
    setup: () => ({ args }),
    template: `<div style="max-width: 22rem"><TagList v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof TagList>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { args: { tags: ['導入', 'オンボーディング', '開発環境'] }, globals: { locale: 'ja' } }

// Many and long tags wrap onto more rows instead of overflowing.
export const ManyLongTags: Story = {
  args: {
    tags: [
      'design-system',
      'accessibility',
      'a-very-long-tag-that-has-no-spaces-in-it-at-all-and-keeps-going',
      'ui',
      'プロダクト全体のデザインレビュー',
    ],
  },
  globals: { theme: 'dark' },
}

// Tags for a visitor without Home (a share link, a public deck signed out):
// pills to read, nothing to press.
export const Plain: Story = { args: { plain: true } }
