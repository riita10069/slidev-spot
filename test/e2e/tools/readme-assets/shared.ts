/// <reference lib="dom" />
// What capture.ts (the stills) and demo.ts (the animated demo) share: the
// log, checked API answers, the sample users, waiting for a page to settle,
// the text a page shows, encoding a screenshot to WebP inside Chrome, and
// running the demo's commands with the time of each piece of output.
import { spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import type { Page } from 'playwright-core'

import type { helpersFor } from '../../harness/product.ts'
import { webpBytes } from './matrix.ts'
import type { Output } from './terminal.ts'

export const log = (line: string) => process.stderr.write(`readme-assets: ${line}\n`)

export type Helpers = ReturnType<typeof helpersFor>

export interface Person {
  username: string
  password: string
  cookie: string
  token: string
}

export function check<T>(what: string, res: { status: number; body: T }, want: number): T {
  if (res.status !== want) throw new Error(`${what} answered ${res.status}: ${JSON.stringify(res.body)}`)
  return res.body
}

// A local user made by the admin, signed in, with an API token.
export async function person(h: Helpers, username: string): Promise<Person> {
  const password = `pw-${randomBytes(12).toString('base64url')}`
  check('POST /api/admin/users', await h.api('/api/admin/users', h.admin(), { method: 'POST', json: { username, password, role: 'user' } }), 201)
  const cookie = await h.signIn(username, password)
  const { token } = await h.newToken(cookie, 'laptop')
  return { username, password, cookie, token }
}

// Waits until the page and its frames have loaded their fonts and images
// and no animation or transition is running.
export async function settled(page: Page): Promise<void> {
  await page.waitForLoadState('load')
  for (const frame of page.frames()) {
    await frame.waitForFunction(
      () =>
        document.fonts.status === 'loaded' &&
        [...document.images].every((i) => i.complete) &&
        document.getAnimations().every((a) => a.playState !== 'running'),
      undefined,
      { timeout: 15_000 },
    )
  }
}

// The text a page shows: its and its frames' text and the values of their
// fields.
export async function shownText(page: Page): Promise<string> {
  const parts: string[] = []
  for (const frame of page.frames()) {
    parts.push(
      await frame.evaluate(() =>
        [document.body?.innerText ?? '', ...[...document.querySelectorAll('input, textarea')].map((e) => (e as HTMLInputElement).value)].join('\n'),
      ),
    )
  }
  return parts.join('\n')
}

// The secrets of secrets that text shows, compared without case.
export function leaks(text: string, secrets: string[]): string[] {
  const shown = text.toLowerCase()
  return secrets.filter((x) => x !== '' && shown.includes(x.toLowerCase()))
}

// A PNG screenshot encoded to WebP by Chrome, on the page enc (any page).
export async function toWebp(enc: Page, png: Buffer, quality: number): Promise<Buffer> {
  const url = await enc.evaluate(
    async ([b64, q]) => {
      const img = new Image()
      img.src = `data:image/png;base64,${b64}`
      await img.decode()
      const canvas = document.createElement('canvas')
      canvas.width = img.naturalWidth
      canvas.height = img.naturalHeight
      canvas.getContext('2d')?.drawImage(img, 0, 0)
      return canvas.toDataURL('image/webp', q)
    },
    [png.toString('base64'), quality] as const,
  )
  return webpBytes(url)
}

// Runs the commands in bash, in dir, and returns what they wrote, timed. A
// failure says what they wrote, with secrets replaced by <secret>. bash
// runs in a process group of its own, so that after timeoutMs the whole
// group (bash, npx and the CLI) is killed and the run fails; a SIGINT or
// SIGTERM to this process is passed on to the group before this process
// ends as it would have.
export function runTimed(commands: string[], dir: string, env: NodeJS.ProcessEnv, secrets: string[], timeoutMs = 180_000): Promise<{ output: Output[]; endMs: number }> {
  return new Promise((resolve, reject) => {
    const started = performance.now()
    const output: Output[] = []
    const written = () => secrets.reduce((text, x) => (x === '' ? text : text.split(x).join('<secret>')), output.map((o) => o.chunk).join(''))
    const child = spawn('bash', ['-e', '-c', commands.join('\n')], { cwd: dir, env, stdio: ['ignore', 'pipe', 'pipe'], detached: true })
    const killGroup = (signal: NodeJS.Signals) => {
      try {
        if (child.pid !== undefined) process.kill(-child.pid, signal)
      } catch {
        // The group has already gone.
      }
    }
    const onSignal = (signal: NodeJS.Signals) => {
      killGroup(signal)
      done()
      process.kill(process.pid, signal)
    }
    const done = () => {
      clearTimeout(timer)
      process.off('SIGINT', onSignal)
      process.off('SIGTERM', onSignal)
    }
    process.once('SIGINT', onSignal)
    process.once('SIGTERM', onSignal)
    const timer = setTimeout(() => {
      killGroup('SIGKILL')
      done()
      reject(new Error(`the commands did not end within ${timeoutMs / 1000} s: ${written()}`))
    }, timeoutMs)
    for (const stream of ['stdout', 'stderr'] as const) {
      child[stream].setEncoding('utf8')
      child[stream].on('data', (chunk: string) => output.push({ stream, chunk, atMs: performance.now() - started }))
    }
    child.on('error', (err) => {
      done()
      reject(err)
    })
    child.on('close', (code, signal) => {
      done()
      if (code !== 0) reject(new Error(`the commands exited with ${code ?? signal}: ${written()}`))
      else resolve({ output, endMs: performance.now() - started })
    })
  })
}
