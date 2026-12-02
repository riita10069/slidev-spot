import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { useI18n } from '../../i18n'
import PublishCommands from './PublishCommands.vue'
import EmptyState from './EmptyState.vue'

// The texts come from the messages of the current locale, so the same story
// is checked in English and Japanese with the Locale toolbar; the English and
// Japanese stories pin it.
const meta = {
  title: 'Molecules/EmptyState',
  component: EmptyState,
<<<<<<< HEAD
  args: { title: '', description: '' },
=======
  args: { title: '', description: '', commands: [
      'export SLIDEV_SPOT_URL=https://spot.example.com SLIDEV_SPOT_TOKEN=$TOKEN',
      'npx https://spot.example.com/cli/slidev-spot.tgz publish .',
    ] },
>>>>>>> origin/main
  render: (args) => ({
    components: { EmptyState, PublishCommands },
    setup() {
      const { t } = useI18n()
      return {
        args,
        title: args.title || t('home.empty.title'),
        description: args.description || t('home.empty.description'),
      }
    },
    template: `<EmptyState v-bind="args" :title="title" :description="description">
      <template #commands><PublishCommands origin="https://spot.example.com" /></template>
    </EmptyState>`,
  }),
} satisfies Meta<typeof EmptyState>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const English: Story = { globals: { locale: 'en' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// Nothing found for a tag: only the title, no help to copy.
export const TitleOnly: Story = {
  render: () => ({
    components: { EmptyState },
    setup: () => ({ t: useI18n().t }),
    template: `<EmptyState :title="t('search.empty.title')" />`,
  }),
}

export const TitleOnlyJapaneseDark: Story = { ...TitleOnly, globals: { locale: 'ja', theme: 'dark' } }
