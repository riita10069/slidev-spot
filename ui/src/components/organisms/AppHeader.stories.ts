import type { Meta, StoryObj } from '@storybook/vue3-vite'
import AppButton from '../atoms/AppButton.vue'
import AppHeader from './AppHeader.vue'

const meta = {
  title: 'Organisms/AppHeader',
  component: AppHeader,
  parameters: { layout: 'fullscreen' },
} satisfies Meta<typeof AppHeader>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

// The default slot holds the header's actions, on the right.
export const WithAction: Story = {
  render: () => ({
    components: { AppHeader, AppButton },
    template: `<AppHeader><AppButton variant="secondary">Sign in</AppButton></AppHeader>`,
  }),
}
