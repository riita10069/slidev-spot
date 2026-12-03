// The browser of the end-to-end tests: playwright-core driving a Chrome that
// is already on the machine (it never downloads one), and browserTest(), which
// gives each test a fresh context and page and saves a screenshot of the page
// to <out>/screenshots when the test fails.
import { existsSync, mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { after, test } from 'node:test'
import { chromium, type Browser, type BrowserContext, type Page } from 'playwright-core'

import { product } from './context.ts'

// Where Chrome or Chromium usually is, tried in this order after CHROME_PATH.
export const chromePaths = [
  '/usr/bin/google-chrome',
  '/usr/bin/google-chrome-stable',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
  '/snap/bin/chromium',
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/Applications/Chromium.app/Contents/MacOS/Chromium',
]

// The Chrome to launch: CHROME_PATH when set, else the first of chromePaths
// that exists. undefined means none was found, and playwright-core then uses
// a browser it installed itself (`npx playwright-core install chromium`).
export function findChrome(env: NodeJS.ProcessEnv, exists: (path: string) => boolean = existsSync): string | undefined {
  if (env.CHROME_PATH) return env.CHROME_PATH
  return chromePaths.find((p) => exists(p))
}

let launched: Promise<Browser> | undefined

export function browser(): Promise<Browser> {
  launched ??= chromium.launch({ executablePath: findChrome(process.env), headless: true }).catch((err: Error) => {
    throw new Error(
      `could not start Chrome (${err.message.split('\n')[0]}). Set CHROME_PATH to a Chrome or Chromium, ` +
        'or install one with `npx playwright-core install chromium` in test/e2e.',
    )
  })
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
