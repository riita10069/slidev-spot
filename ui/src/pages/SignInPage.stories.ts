import type { Meta, StoryObj } from '@storybook/vue3-vite'
import SignInPage from './SignInPage.vue'

// The error and throttled states are on Organisms/SignInForm; sending this
// form in Storybook has no API to reach and shows the generic error.
const meta = {
  title: 'Pages/SignInPage',
  component: SignInPage,
  parameters: { layout: 'fullscreen' },
} satisfies Meta<typeof SignInPage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Light: Story = { globals: { theme: 'light' } }

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }
