import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import AppHeading from './AppHeading.vue'

const meta = {
  title: 'Atoms/AppHeading',
  component: AppHeading,
  argTypes: {
    level: { control: 'inline-radio', options: [1, 2, 3] },
    size: { control: 'inline-radio', options: ['lg', 'xl', '2xl', '3xl'] },
  },
  args: { level: 2, size: 'xl' },
  render: (args) => ({
    components: { AppHeading },
    setup: () => ({ args, t: useI18n().t }),
    template: `<AppHeading v-bind="args">{{ t('home.empty.title') }}</AppHeading>`,
  }),
} satisfies Meta<typeof AppHeading>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const PageTitle: Story = { args: { level: 1, size: '3xl' } }

export const Sizes: Story = {
  render: () => ({
    components: { AppHeading },
    setup: () => ({ t: useI18n().t, sizes: ['3xl', '2xl', 'xl', 'lg'] as const }),
    template: `
      <div style="display: grid; gap: var(--space-4)">
        <AppHeading v-for="size in sizes" :key="size" :level="2" :size="size">
          {{ t('home.empty.title') }}
        </AppHeading>
      </div>`,
  }),
}

// A long heading in a narrow column wraps without overflowing.
export const LongInNarrowColumn: Story = {
  render: () => ({
    components: { AppHeading },
    setup: () => ({ t: useI18n().t }),
    template: `
      <div style="width: 18rem">
        <AppHeading :level="2" size="2xl">{{ t('home.empty.description') }}</AppHeading>
      </div>`,
  }),
}
