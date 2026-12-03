import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { ref } from 'vue'
import type { Visibility, VisibilityLevel } from '../../api/client'
import { sampleGroups } from '../../test/fake-deck-api'
import VisibilityPicker from './VisibilityPicker.vue'

// Save takes the choice as the saved one straight away, as the dialog does
// once the API answers.
const meta = {
  title: 'Organisms/VisibilityPicker',
  component: VisibilityPicker,
  args: { visibility: { level: 'private', groups: [] }, groups: sampleGroups },
  render: (args) => ({
    components: { VisibilityPicker },
    setup: () => {
      const visibility = ref<Visibility>(args.visibility)
      const saved = ref(false)
      const save = (level: VisibilityLevel, ids: number[]) => {
        visibility.value = { level, groups: sampleGroups.filter((g) => ids.includes(g.id)) }
        saved.value = true
      }
      return { args, visibility, saved, save }
    },
    template: `<div style="max-width: 38rem"><VisibilityPicker v-bind="args" :visibility="visibility" :saved="saved" @save="save" /></div>`,
  }),
} satisfies Meta<typeof VisibilityPicker>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

// Shared with a group: the checkboxes show, one with a long name.
export const Groups: Story = { args: { visibility: { level: 'groups', groups: [sampleGroups[1]!] } } }

export const GroupsJapaneseDark: Story = {
  args: { visibility: { level: 'groups', groups: [sampleGroups[1]!] } },
  globals: { locale: 'ja', theme: 'dark' },
}

export const JapaneseMobile: Story = {
  args: { visibility: { level: 'public', groups: [] } },
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}

// Choose Groups to see the note.
export const NoGroups: Story = { args: { groups: [] } }

export const Saving: Story = { args: { visibility: { level: 'signed_in', groups: [] }, pending: true } }

export const Refused: Story = {
  args: { visibility: { level: 'groups', groups: [] }, error: 'Choose at least one group you are a member of.' },
}
