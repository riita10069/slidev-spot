/// <reference lib="dom" />
// The README's animated demo of the core loop, recorded from a running
// product: the served CLI publishes a deck from a terminal, and the deck is
// then on the home screen, opened, and turned a slide or two.
//
// The terminal is real: the commands shown are the ones run, in bash in the
// deck's directory, with the CLI the product serves
// (npx <app>/cli/slidev-spot.tgz publish . --prebuilt dist), a fresh npm
// cache (so npx fetches it as on a first run) and LANG for the language.
// The token comes from a variable the commands never print. What the
// process wrote, and when, is drawn line by line in a terminal page
// (terminal.ts) set with page.setContent. The browser part is the app in
// the same (light) colour scheme, signed in as the deck's owner. Every frame
// is a screenshot encoded to WebP by Chrome, and the frames are muxed into
// one animated WebP (animated-webp.ts), checked against the limits of
// matrix.ts and decoded in Chrome before it is written.
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, join } from 'node:path'
import type { Browser, Page } from 'playwright-core'

import type { Running } from '../../harness/context.ts'
import { repo } from '../../harness/launch.ts'
import { eventually, slidevDeck } from '../../harness/product.ts'
import { mux, parse, totalMs, type Frame } from './animated-webp.ts'
import { assetsDir, demoFile, demoProblems, demoQuality, demoTheme, deviceScaleFactor, languages, viewport, type Lang } from './matrix.ts'
import { check, leaks, log, person, runTimed, settled, shownText, toWebp, type Helpers } from './shared.ts'
import { lines, palette, terminalFrames, terminalPage, type Line, type Output } from './terminal.ts'

// The deck the demo publishes, the title its first slide shows, and the
// headings of the two slides it turns to.
const deck = { name: 'sales-pitch', title: 'Lumen Analytics', slides: ['Problem', '導入効果'] }

// Decks the owner already has, so the home screen is not empty.
const others = ['team-theme', 'design-review']

// How long the browser frames stay, in milliseconds.
const browserTiming = { home: 1500, hover: 700, press: 300, open: 1500, slide: 1300, end: 2000 } as const

const locales: Record<Lang, string> = { en: 'en_US.UTF-8', ja: 'ja_JP.UTF-8' }

// The environment of the terminal: the caller's, without anything that
// would pick the CLI's language, server or token or npm's cache, then LANG,
// the token in SPOT_TOKEN, and a new npm cache.
function terminalEnv(lang: Lang, token: string, npmCache: string): NodeJS.ProcessEnv {
  const env: NodeJS.ProcessEnv = {}
  for (const [k, v] of Object.entries(process.env)) {
    if (/^(LC_ALL|LC_MESSAGES|LANG|LANGUAGE|SLIDEV_SPOT_.*|SPOT_TOKEN|npm_config_.*|NPM_CONFIG_.*)$/.test(k)) continue
    env[k] = v
  }
  return { ...env, LANG: locales[lang], SPOT_TOKEN: token, npm_config_cache: npmCache, npm_config_update_notifier: 'false', NO_UPDATE_NOTIFIER: '1' }
}

// Decodes the animation in Chrome (ImageDecoder, on the app's origin: it
// needs a secure context) and returns its frame count and the duration of
// each frame in milliseconds.
async function decodeInChrome(page: Page, webp: Buffer): Promise<{ animated: boolean; durations: number[]; width: number }> {
  return page.evaluate(async (b64) => {
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))
    const decoder = new ImageDecoder({ data: bytes, type: 'image/webp' })
    await decoder.tracks.ready
    const track = decoder.tracks.selectedTrack
    if (track === null) throw new Error('Chrome found no image track')
    const durations: number[] = []
    let width = 0
    for (let i = 0; i < track.frameCount; i++) {
      const { image } = await decoder.decode({ frameIndex: i })
      durations.push(Math.round((image.duration ?? 0) / 1000))
      width = image.displayWidth
      image.close()
    }
    decoder.close()
    return { animated: track.animated, durations, width }
  }, webp.toString('base64'))
}

// Draws an arrow pointer with its tip at the point, above everything and
// in the page's text colour with a white edge, as a system pointer looks.
async function pointer(page: Page, at: { x: number; y: number }): Promise<void> {
  await page.evaluate(({ x, y }) => {
    const el = document.createElement('div')
    el.setAttribute('aria-hidden', 'true')
    el.dataset.demoPointer = ''
    el.style.cssText = `position: fixed; left: ${x}px; top: ${y}px; width: 22px; height: 32px; z-index: 2147483647; pointer-events: none;`
    el.innerHTML =
      '<svg viewBox="0 0 22 32" width="22" height="32"><path d="M1 1 L1 25 L7 19.5 L11 29 L15 27.3 L11 18 L19 18 Z" fill="#18181b" stroke="#ffffff" stroke-width="2" stroke-linejoin="round"/></svg>'
    document.body.append(el)
  }, at)
}

export interface Recorded {
  file: string
  bytes: number
  frames: number
  ms: number
}

// Records the demo in lang on the product site (fresh, with no users but
// the admin) and writes it to docs/assets. secrets are what no frame may
// show besides the owner's password and token.
export async function demo(browser: Browser, site: Running, h: Helpers, lang: Lang, secrets: string[]): Promise<Recorded> {
  const file = demoFile(lang)
  const owner = await person(h, 'aiko')
  const hidden = [...secrets, owner.password, owner.token, h.admin().token]
  for (const name of others) check(`publishing ${name}`, await h.publish({ token: owner.token }, name, slidevDeck(name)), 201)

  // The terminal: exactly these commands run.
  const files = slidevDeck(deck.name)
  const commands = [
    `export SLIDEV_SPOT_URL=${site.appUrl}`,
    'export SLIDEV_SPOT_TOKEN="$SPOT_TOKEN"',
    `npx ${site.appUrl}/cli/slidev-spot.tgz publish . --prebuilt ${basename(files.dist)}`,
  ]
  const npmCache = mkdtempSync(join(tmpdir(), 'slidev-spot-demo-npm-'))
  let got: { output: Output[]; endMs: number }
  try {
    got = await runTimed(commands, files.dir, terminalEnv(lang, owner.token, npmCache), hidden)
  } finally {
    rmSync(npmCache, { recursive: true, force: true })
  }
  const output = lines(got.output, got.endMs)
  const all: Line[] = [...commands.map((text): Line => ({ kind: 'command', text, atMs: 0 })), ...output]
  const leaked = leaks(all.map((l) => l.text).join('\n'), hidden)
  if (leaked.length > 0) throw new Error(`${file}: the terminal would show ${leaked.length} secret(s)`)
  for (const l of output) log(`${file}: ${l.kind} +${Math.round(l.atMs)} ms ${l.text}`)
  const url = output.find((l) => l.kind === 'stdout' && l.text.startsWith(`${site.appUrl}/decks/`))?.text
  if (url === undefined) throw new Error(`${file}: the CLI printed no deck page on stdout`)

  const context = await browser.newContext({
    viewport,
    deviceScaleFactor,
    locale: languages.find((l) => l.lang === lang)?.locale ?? 'en-US',
    colorScheme: demoTheme,
    timezoneId: 'UTC',
    reducedMotion: 'no-preference',
  })
  try {
    const enc = await context.newPage()
    const frames: Frame[] = []
    const shot = async (page: Page, durationMs: number) => {
      await settled(page)
      const shownLeaks = leaks(await shownText(page), hidden)
      if (shownLeaks.length > 0) throw new Error(`${file}: frame ${frames.length} would show ${shownLeaks.length} secret(s)`)
      frames.push({ webp: await toWebp(enc, await page.screenshot({ type: 'png' }), demoQuality), durationMs })
    }

    const terminal = await context.newPage()
    const colours = palette(readFileSync(join(repo, 'ui/src/styles/tokens.css'), 'utf8'))
    const title = `~/${deck.name}`
    for (const f of terminalFrames(commands, output)) {
      await terminal.setContent(terminalPage(colours, title, `${deck.name} $`, f))
      await shot(terminal, f.durationMs)
    }
    await terminal.close()

    await h.signInBrowser(context, owner.username, owner.password)
    const page = await context.newPage()
    await page.goto(site.appUrl)
    const card = page.locator('.results .deck-card').filter({ hasText: deck.title })
    await eventually('the three deck cards', async () => ((await page.locator('.results .deck-card').count()) === others.length + 1 ? true : undefined))
    await card.waitFor()
    await shot(page, browserTiming.home)
    // Screenshots have no mouse pointer: one is drawn where the mouse is,
    // over the card, as it is pressed.
    const box = await card.boundingBox()
    if (box === null) throw new Error(`${file}: the card of ${deck.name} is not shown`)
    const at = { x: Math.round(box.x + box.width * 0.6), y: Math.round(box.y + box.height * 0.4) }
    await page.mouse.move(at.x, at.y)
    await pointer(page, at)
    await shot(page, browserTiming.hover)
    await page.mouse.down()
    await shot(page, browserTiming.press)
    await page.mouse.up()
    await page.evaluate(() => document.querySelector('[data-demo-pointer]')?.remove())
    const deckFrame = page.frameLocator('iframe.frame')
    await deckFrame.getByRole('heading', { level: 1, name: deck.title }).waitFor({ state: 'visible' })
    if (new URL(page.url()).pathname !== new URL(url).pathname) throw new Error(`${file}: the card opened ${page.url()}, not ${url} that the CLI printed`)
    // The deck page moves the focus into the frame once it loads, so the
    // arrow key turns the slide.
    await page.waitForFunction(() => document.activeElement?.matches('iframe.frame') === true)
    await shot(page, browserTiming.open)
    for (const [i, heading] of deck.slides.entries()) {
      await page.keyboard.press('ArrowRight')
      await deckFrame.getByRole('heading', { name: heading }).first().waitFor({ state: 'visible' })
      await shot(page, i === deck.slides.length - 1 ? browserTiming.end : browserTiming.slide)
    }

    const webp = mux(frames)
    const animation = parse(webp)
    const ms = totalMs(animation)
    const problems = demoProblems(file, webp.length, ms)
    if (problems.length > 0) throw new Error(problems.join('\n'))
    // Played back in Chrome: every frame there, each as long as it should be.
    const player = await context.newPage()
    await player.goto(`${site.appUrl}/healthz`)
    const played = await decodeInChrome(player, webp)
    const want = frames.map((f) => f.durationMs)
    if (!played.animated || JSON.stringify(played.durations) !== JSON.stringify(want) || played.width !== animation.width) {
      throw new Error(`${file}: Chrome decodes ${played.durations.length} frames of ${JSON.stringify(played.durations)} ms (animated: ${played.animated}), not ${JSON.stringify(want)}`)
    }
    writeFileSync(join(repo, assetsDir, file), webp)
    log(`${file} ${frames.length} frames, ${(ms / 1000).toFixed(1)} s, ${(webp.length / 1e6).toFixed(2)} MB, plays in Chrome`)
    return { file, bytes: webp.length, frames: frames.length, ms }
  } finally {
    await context.close()
  }
}
