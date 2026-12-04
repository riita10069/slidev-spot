// What `make readme-assets` captures and the rules its output keeps: every
// screen in every language and colour scheme, the file each still is
// written to, the viewport, and the size budget of a still. Pure, so
// tools/readme-assets.test.ts checks it without a browser.

// The screens, in the order they are captured. hero-list and hero-deck are
// the README's lead pictures; the others show one feature each.
export const screens = [
  'hero-list', // home with the deck cards
  'hero-deck', // a deck open
  'signin', // the sign-in screen, with single sign-on
  'publish', // Settings: "Publish from your terminal"
  'view', // a colleague's deck that aiko may see, on its second slide
  'search', // the home screen with a search
  'share', // the Share dialog: visibility and a new link
  'versions', // a deck's version history
  'stats', // a deck's Views panel
  'mcp', // Settings: MCP clients
] as const
export type Screen = (typeof screens)[number]

// The README languages and the browser locale each is captured in.
export const languages = [
  { lang: 'en', locale: 'en-US' },
  { lang: 'ja', locale: 'ja-JP' },
] as const
export type Lang = (typeof languages)[number]['lang']

export const themes = ['light', 'dark'] as const
export type Theme = (typeof themes)[number]

// Every still is this CSS size at this device pixel ratio, encoded as WebP
// at this quality (0..1, as canvas.toDataURL takes it).
export const viewport = { width: 1440, height: 900 } as const
export const deviceScaleFactor = 2
export const webpQuality = 0.85

// A still may be at most this many bytes (500 KB, KB being 10^3 bytes as in
// make image-size).
export const stillBudgetBytes = 500_000

export const assetsDir = 'docs/assets'

export interface Still {
  screen: Screen
  lang: Lang
  locale: string
  theme: Theme
  // The file name in docs/assets.
  file: string
}

export function stillFile(screen: Screen, lang: Lang, theme: Theme): string {
  return `${screen}-${lang}-${theme}.webp`
}

// Every still, grouped by language and theme (one browser context each),
// screens in their order.
export function matrix(): Still[] {
  return languages.flatMap(({ lang, locale }) =>
    themes.flatMap((theme) => screens.map((screen) => ({ screen, lang, locale, theme, file: stillFile(screen, lang, theme) }))),
  )
}

// The bytes of a WebP data URL from canvas.toDataURL. A browser that cannot
// encode WebP silently returns a PNG instead; that is an error here.
export function webpBytes(dataUrl: string): Buffer {
  const prefix = 'data:image/webp;base64,'
  if (!dataUrl.startsWith(prefix)) {
    throw new Error(`the browser did not encode WebP (got ${JSON.stringify(dataUrl.slice(0, 30))}): use a Chrome or Chromium`)
  }
  const bytes = Buffer.from(dataUrl.slice(prefix.length), 'base64')
  if (bytes.subarray(0, 4).toString('latin1') !== 'RIFF' || bytes.subarray(8, 12).toString('latin1') !== 'WEBP') {
    throw new Error('the encoded still is not a RIFF WEBP file')
  }
  return bytes
}

// One line per still over the budget, naming it and its size; [] when all
// fit.
export function overBudget(stills: { file: string; bytes: number }[], budget = stillBudgetBytes): string[] {
  return stills
    .filter((s) => s.bytes > budget)
    .map((s) => `${s.file} is ${(s.bytes / 1000).toFixed(1)} KB, over the budget of ${budget / 1000} KB`)
}
