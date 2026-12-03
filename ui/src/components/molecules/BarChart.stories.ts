import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { sampleStats } from '../../test/fake-deck-api'
import BarChart from './BarChart.vue'

// The first sample deck's opens of each day, and how far its views got.
const days = sampleStats.days.map(({ date, opens }) => ({ label: date, short: date.slice(5).replace('-', '/'), value: opens }))
const pages = sampleStats.pages.map(({ page, views }) => ({ label: String(page), value: views }))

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

export const Pages: Story = {
  args: { caption: 'How far viewers got', labelHeading: 'Page', valueHeading: 'Views', bars: pages, ticks: 12 },
}

export const PagesDark: Story = { ...Pages, globals: { theme: 'dark' } }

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

// Many pages: every few get a label.
export const ManyPages: Story = {
  args: {
    caption: 'How far viewers got',
    labelHeading: 'Page',
    valueHeading: 'Views',
    bars: Array.from({ length: 40 }, (_, i) => ({ label: String(i + 1), value: 200 - i * 4 })),
    ticks: 12,
  },
}

// No values yet: a flat baseline.
export const AllZero: Story = { args: { bars: days.map((b) => ({ ...b, value: 0 })) } }
