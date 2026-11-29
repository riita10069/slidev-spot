import type { Decorator, Preview } from '@storybook/vue3-vite'
import { ref } from 'vue'
import '../src/styles/tokens.css'
import '../src/styles/base.css'

type Theme = 'os' | 'light' | 'dark'
type Locale = 'en' | 'ja'

// The story is keyed by the locale, so switching it remounts the story and
// useI18n reads the new <html lang>, the same way the server sets it.
const locale = ref<Locale>('en')

const withThemeAndLocale: Decorator = (story, context) => {
  const root = document.documentElement
  const theme = context.globals.theme as Theme
  if (theme === 'light' || theme === 'dark') root.dataset.theme = theme
  else delete root.dataset.theme
  locale.value = context.globals.locale === 'ja' ? 'ja' : 'en'
  root.lang = locale.value
  return {
    components: { story },
    setup: () => ({ locale }),
    template: '<story :key="locale" />',
  }
}

const preview: Preview = {
  globalTypes: {
    theme: {
      description: 'Colour theme',
      toolbar: {
        title: 'Theme',
        icon: 'mirror',
        items: [
          { value: 'os', title: 'Follow the OS' },
          { value: 'light', title: 'Light', icon: 'sun' },
          { value: 'dark', title: 'Dark', icon: 'moon' },
        ],
        dynamicTitle: true,
      },
    },
    locale: {
      description: 'Language',
      toolbar: {
        title: 'Locale',
        icon: 'globe',
        items: [
          { value: 'en', title: 'English' },
          { value: 'ja', title: '日本語' },
        ],
        dynamicTitle: true,
      },
    },
  },
  initialGlobals: { theme: 'os', locale: 'en' },
  decorators: [withThemeAndLocale],
  parameters: {
    // The page background comes from the tokens (body in base.css), so it
    // follows the theme toolbar.
    backgrounds: { disable: true },
  },
}

export default preview
