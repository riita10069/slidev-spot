import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleStats } from '../../test/fake-deck-api'
import BarChart from './BarChart.vue'

// The first sample deck's opens of each day.
const days = sampleStats.days.map(({ date, opens }) => ({ label: date, short: date.slice(5).replace('-', '/'), value: opens }))

const meta = {
  title: 'Molecules/BarChart',
  component: BarChart,
  args: { caption: 'Opens per day', labelHeading: 'Day', valueHeading: 'Opens', bars: days },
  render: (args) => ({
    components: { BarChart },
    setup: () => ({ args }),
    template: `<div style="max-width: 48rem"><BarChart v-bind="args" /></div>`,
  }),
} satisfies Meta<typeof BarChart>

export default meta
type Story = StoryObj<typeof meta>

export const Days: Story = {}

export const DaysDark: Story = { globals: { theme: 'dark' } }

// A dozen made-up bars with every label shown.
export const ManyBars: Story = {
  args: {
    caption: 'Cups of coffee per hour',
    labelHeading: 'Hour',
    valueHeading: 'Cups',
    bars: [3, 9, 14, 11, 7, 12, 6, 4, 8, 10, 5, 2].map((value, i) => ({ label: `${i + 8}:00`, value })),
    ticks: 12,
  },
}

export const ManyBarsDark: Story = { ...ManyBars, globals: { theme: 'dark' } }

// Japanese labels under the bars, on a phone: at most six of them, none cut.
export const JapaneseMobile: Story = {
  args: {
    caption: '日ごとの開かれた回数',
    labelHeading: '日付',
    valueHeading: '回数',
    bars: sampleStats.days.map(({ date, opens }) => ({ label: date, short: `${Number(date.slice(5, 7))}月${Number(date.slice(8))}日`, value: opens })),
  },
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}

// Many bars: every few get a label.
export const ManyLabels: Story = {
  args: {
    caption: 'Made-up counts',
    labelHeading: 'Item',
    valueHeading: 'Count',
    bars: Array.from({ length: 40 }, (_, i) => ({ label: String(i + 1), value: 200 - i * 4 })),
    ticks: 12,
  },
}

// No values yet: a flat baseline.
export const AllZero: Story = { args: { bars: days.map((b) => ({ ...b, value: 0 })) } }
