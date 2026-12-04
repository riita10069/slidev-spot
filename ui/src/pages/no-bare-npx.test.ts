import { describe, expect, it } from 'vitest'
import { messages } from '../i18n'

// The CLI is not on npm, so `npx` must fetch it from this server: a bare
// package name would run whatever the registry has under that name.
const bare = ['npx', 'slidev-spot'].join(' ')
const sources = import.meta.glob<string>('../**/*.vue', { query: '?raw', import: 'default', eager: true })

describe('publish hints', () => {
  it('never tell anyone to run the CLI from the npm registry', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(10)
    for (const [file, text] of Object.entries(sources)) expect(text, file).not.toContain(bare)
    for (const [lang, m] of Object.entries(messages)) {
      for (const [key, value] of Object.entries(m)) expect(value, `${lang} ${key}`).not.toContain(bare)
    }
  })
})
