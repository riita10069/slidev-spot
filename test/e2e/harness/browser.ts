// The browser of the end-to-end tests: playwright-core driving a Chrome that
// is already on the machine (it never downloads one), and browserTest(), which
// gives each test a fresh context and page and saves a screenshot of the page
// to <out>/screenshots when the test fails.
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { after, test } from 'node:test'
import type { Browser, BrowserContext, Page } from 'playwright-core'

import { launchChrome } from './chrome.ts'
import { product } from './context.ts'

export { chromePaths, findChrome } from './chrome.ts'

let launched: Promise<Browser> | undefined

export function browser(): Promise<Browser> {
  launched ??= launchChrome()
  return launched
}

after(async () => {
  if (launched !== undefined) await (await launched.catch(() => undefined))?.close()
})

// A file name for a test's screenshot: its name with anything but letters,
// digits, '.', '_' and '-' turned into '-'.
export function screenshotName(name: string): string {
  const safe = name.replace(/[^A-Za-z0-9._-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 120)
  return `${safe || 'test'}.png`
}

// A node:test test with a fresh browser context and page. When fn throws, the
// page is saved to <out>/screenshots/<name>.png before the test fails.
export function browserTest(name: string, fn: (page: Page, context: BrowserContext) => Promise<void>): void {
  test(name, async () => {
    const context = await (await browser()).newContext({ locale: 'en-US' })
    const page = await context.newPage()
    try {
      await fn(page, context)
    } catch (err) {
      const dir = join(product().outDir, 'screenshots')
      mkdirSync(dir, { recursive: true })
      const path = join(dir, screenshotName(name))
      await page.screenshot({ path, fullPage: true }).then(
        () => process.stderr.write(`screenshot of the failed test: ${path}\n`),
        (shot: Error) => process.stderr.write(`no screenshot of the failed test: ${shot.message}\n`),
      )
      throw err
    } finally {
      await context.close()
    }
  })
}
