import type { Meta, StoryObj } from '@storybook/vue3-vite'
import AppHeading from '../atoms/AppHeading.vue'
import AppHeader from '../organisms/AppHeader.vue'
import PageLayout from './PageLayout.vue'

const meta = {
  title: 'Templates/PageLayout',
  component: PageLayout,
  parameters: { layout: 'fullscreen' },
  render: () => ({
    components: { PageLayout, AppHeader, AppHeading },
    template: `
      <PageLayout>
        <template #header><AppHeader /></template>
        <AppHeading :level="1" size="3xl">Page title</AppHeading>
        <div style="margin-top: var(--space-6); height: 16rem; border: 1px dashed var(--color-border-strong); border-radius: var(--radius-lg)" />
      </PageLayout>`,
  }),
} satisfies Meta<typeof PageLayout>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}
