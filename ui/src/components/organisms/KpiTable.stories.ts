import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { busyKpiWeeks, emptyKpiWeeks, kpiWeeks } from '../../test/admin-fixtures'
import KpiTable from './KpiTable.vue'

// Twelve weeks of usage, as an admin sees them: five columns, the newest
// week with operations opened at its counts by kind; a phone shows a card
// a week.
const meta = {
  title: 'Organisms/KpiTable',
  component: KpiTable,
  args: { weeks: kpiWeeks },
  render: (args) => ({
    components: { KpiTable },
    setup: () => ({ args }),
    template: `<div style="max-width: 72rem"><KpiTable v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof KpiTable>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// Japanese labels are longer than the cells: the headers wrap between
// words, the counts stay on one line.
export const LongJapaneseLabels: Story = { globals: { locale: 'ja' } }

export const JapaneseDarkMobile: Story = { globals: { locale: 'ja', theme: 'dark', viewport: { value: 'mobile1' } } }

// A week with no operations has no AI client share: a dash, not 0%.
export const NullShare: Story = { args: { weeks: kpiWeeks.slice(4, 7) } }

// A big instance: numbers in the thousands keep their columns aligned.
export const LargeNumbers: Story = { args: { weeks: [...kpiWeeks.slice(-3, -1), ...busyKpiWeeks] } }

// A new instance: nothing counted in any week.
export const Empty: Story = { args: { weeks: emptyKpiWeeks } }

export const EmptyJapaneseDark: Story = { args: { weeks: emptyKpiWeeks }, globals: { locale: 'ja', theme: 'dark' } }
