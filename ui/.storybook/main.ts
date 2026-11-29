import type { StorybookConfig } from '@storybook/vue3-vite'

// No addons: the theme and locale toolbars are plain globalTypes with a
// decorator in preview.ts.
const config: StorybookConfig = {
  stories: ['../src/**/*.stories.ts'],
  addons: [],
  framework: { name: '@storybook/vue3-vite', options: {} },
  core: { disableTelemetry: true },
}

export default config
