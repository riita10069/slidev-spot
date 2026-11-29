import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

// The built UI is embedded in the Go binary from internal/web/dist. That
// directory is emptied on every build, so the build writes dist/.gitkeep back:
// it keeps the directory in git and lets `go build` work before any UI build.
export default defineConfig({
  plugins: [
    vue(),
    {
      name: 'keep-dist-gitkeep',
      apply: 'build',
      generateBundle() {
        this.emitFile({ type: 'asset', fileName: '.gitkeep', source: '' })
      },
    },
  ],
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
  },
})
