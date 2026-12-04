// Finding and starting the Chrome that playwright-core drives: one that is
// already on the machine (it never downloads one). Kept apart from
// browser.ts, which registers node:test hooks, so a plain script such as
// tools/readme-assets/capture.ts can start Chrome too.
import { existsSync } from 'node:fs'
import { chromium, type Browser } from 'playwright-core'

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

// Starts a headless Chrome, or fails naming how to get one.
export function launchChrome(): Promise<Browser> {
  return chromium.launch({ executablePath: findChrome(process.env), headless: true }).catch((err: Error) => {
    throw new Error(
      `could not start Chrome (${err.message.split('\n')[0]}). Set CHROME_PATH to a Chrome or Chromium, ` +
        'or install one with `npx playwright-core install chromium` in test/e2e.',
    )
  })
}
