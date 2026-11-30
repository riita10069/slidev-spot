import type { Meta, StoryObj } from '@storybook/vue3-vite'
import type { CreatedApiToken } from '../../api/client'
import type { MessageKey } from '../../i18n/en'
import { useI18n } from '../../i18n'
import TokenCreateForm from './TokenCreateForm.vue'

const created: CreatedApiToken = {
  id: 4,
  name: 'laptop CLI',
  createdAt: '2026-11-30T09:12:00Z',
  token: 'ssp_3q2-7Vx0mZkQWm8yH1d4b9sXcT6pLrA0eNfGuJiKoYw',
}

// The error is a message key, translated in the story's locale. Done hides
// the token, as the page does.
const story = (key: MessageKey | null, token: CreatedApiToken | null) => () => ({
  components: { TokenCreateForm },
  data: () => ({ token }),
  setup: () => ({ error: key && useI18n().t(key) }),
  template: `<div style="max-width: 26rem"><TokenCreateForm :error="error" :created="token" @dismiss="token = null" /></div>`,
})

const meta = {
  title: 'Organisms/TokenCreateForm',
  component: TokenCreateForm,
  render: story(null, null),
} satisfies Meta<typeof TokenCreateForm>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const InvalidName: Story = { render: story('settings.error.invalid_token_name', null) }

// Right after creation: the token, once, with copy and Done.
export const Created: Story = { render: story(null, created) }

export const CreatedDark: Story = { render: story(null, created), globals: { theme: 'dark' } }

export const CreatedJapanese: Story = { render: story(null, created), globals: { locale: 'ja' } }

export const CreatedMobile: Story = { render: story(null, created), globals: { viewport: { value: 'mobile1' } } }
