import type { Decorator, Meta, StoryObj } from '@storybook/vue3-vite'
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import SignInPage from './SignInPage.vue'

// The error and throttled states of the form are on Organisms/SignInForm;
// sending this form in Storybook has no API to reach and shows the generic
// error.
//
// parameters.sso marks <html> the way the server does when OIDC is set up,
// and parameters.path is the sign-in URL the page opens at (the server sends
// a failed SSO sign-in to /signin?error=...). The page mounts once the
// story's router is there.
const withServer: Decorator = (story, context) => {
  const root = document.documentElement
  if (context.parameters.sso) root.dataset.sso = 'on'
  else delete root.dataset.sso
  const path = (context.parameters.path as string | undefined) ?? '/signin'
  return {
    components: { story },
    setup() {
      const ready = ref(false)
      void useRouter()
        .replace(path)
        .then(() => (ready.value = true))
      return { ready }
    },
    template: '<story v-if="ready" />',
  }
}

const meta = {
  title: 'Pages/SignInPage',
  component: SignInPage,
  parameters: { layout: 'fullscreen' },
  decorators: [withServer],
} satisfies Meta<typeof SignInPage>

export default meta
type Story = StoryObj<typeof meta>

export const Default: Story = {}

export const Light: Story = { globals: { theme: 'light' } }

export const Dark: Story = { globals: { theme: 'dark' } }

export const Japanese: Story = { globals: { locale: 'ja' } }

export const JapaneseDark: Story = { globals: { locale: 'ja', theme: 'dark' } }

export const Mobile: Story = { globals: { viewport: { value: 'mobile1' } } }

// With OIDC set up: SSO first, the password form below.
export const SSO: Story = { parameters: { sso: true, path: '/signin?next=%2Fadmin' } }

export const SSODark: Story = { parameters: { sso: true }, globals: { theme: 'dark' } }

export const SSOJapanese: Story = { parameters: { sso: true }, globals: { locale: 'ja' } }

export const SSOJapaneseDark: Story = { parameters: { sso: true }, globals: { locale: 'ja', theme: 'dark' } }

export const SSOMobileJapanese: Story = {
  parameters: { sso: true },
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}

// Back from the identity provider with an error.
export const SSOFailed: Story = { parameters: { sso: true, path: '/signin?error=sso_failed' } }

export const SSOFailedJapaneseDark: Story = {
  parameters: { sso: true, path: '/signin?error=sso_failed' },
  globals: { locale: 'ja', theme: 'dark' },
}

export const SSOUnavailable: Story = { parameters: { sso: true, path: '/signin?error=sso_unavailable' } }

export const SSOUnavailableJapanese: Story = {
  parameters: { sso: true, path: '/signin?error=sso_unavailable' },
  globals: { locale: 'ja' },
}

export const SSOUnavailableMobileJapanese: Story = {
  parameters: { sso: true, path: '/signin?error=sso_unavailable' },
  globals: { locale: 'ja', viewport: { value: 'mobile1' } },
}
