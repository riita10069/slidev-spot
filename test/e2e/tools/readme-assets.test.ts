import assert from 'node:assert/strict'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { test } from 'node:test'

import { repo } from '../harness/launch.ts'
import { assetsDir, demoFile, languages, matrix, overBudget, screens, stillBudgetBytes, stillFile, themes, webpBytes } from './readme-assets/matrix.ts'

test('the matrix has every screen in every language and theme, once', () => {
  const stills = matrix()
  assert.equal(stills.length, screens.length * languages.length * themes.length)
  assert.equal(new Set(stills.map((s) => s.file)).size, stills.length)
  for (const screen of screens) {
    for (const { lang, locale } of languages) {
      for (const theme of themes) {
        const found = stills.filter((s) => s.screen === screen && s.lang === lang && s.theme === theme)
        assert.equal(found.length, 1, `${screen} ${lang} ${theme}`)
        assert.equal(found[0]?.locale, locale)
        assert.equal(found[0]?.file, `${screen}-${lang}-${theme}.webp`)
      }
    }
  }
})

test('the matrix keeps one language and theme together, the screens in their order', () => {
  const stills = matrix()
  const first = stills.slice(0, screens.length)
  assert.deepEqual(
    first.map((s) => s.screen),
    [...screens],
  )
  assert.ok(first.every((s) => s.lang === 'en' && s.theme === 'light'))
  assert.deepEqual(screens.slice(0, 2), ['hero-list', 'hero-deck'])
  assert.deepEqual([...screens].sort(), ['hero-deck', 'hero-list', 'mcp', 'publish', 'search', 'share', 'signin', 'stats', 'versions', 'view'])
})

test('stillFile names a still after its screen, language and theme', () => {
  assert.equal(stillFile('hero-list', 'en', 'light'), 'hero-list-en-light.webp')
  assert.equal(stillFile('mcp', 'ja', 'dark'), 'mcp-ja-dark.webp')
})

test('overBudget names each still over the budget, and only those', () => {
  assert.equal(stillBudgetBytes, 500_000)
  assert.deepEqual(overBudget([{ file: 'a.webp', bytes: 1 }, { file: 'b.webp', bytes: 500_000 }]), [])
  assert.deepEqual(overBudget([{ file: 'a.webp', bytes: 500_001 }, { file: 'b.webp', bytes: 20 }]), [
    'a.webp is 500.0 KB, over the budget of 500 KB',
  ])
  assert.deepEqual(overBudget([{ file: 'c.webp', bytes: 1500 }], 1000), ['c.webp is 1.5 KB, over the budget of 1 KB'])
})

test('webpBytes takes a WebP data URL and refuses anything else', () => {
  const webp = Buffer.concat([Buffer.from('RIFF'), Buffer.alloc(4), Buffer.from('WEBPVP8 ')])
  assert.deepEqual(webpBytes(`data:image/webp;base64,${webp.toString('base64')}`), webp)
  // What Chrome returns when it cannot encode WebP.
  assert.throws(() => webpBytes('data:image/png;base64,iVBORw0KGgo='), /did not encode WebP/)
  assert.throws(() => webpBytes(`data:image/webp;base64,${Buffer.from('not a webp file').toString('base64')}`), /not a RIFF WEBP/)
})

test('docs/assets has the stills of the matrix, each a WebP within the budget, the demos and the badges, nothing else', () => {
  const dir = join(repo, assetsDir)
  const files = matrix().map((s) => s.file)
  for (const file of files) {
    const bytes = readFileSync(join(dir, file))
    assert.doesNotThrow(() => webpBytes(`data:image/webp;base64,${bytes.toString('base64')}`), file)
    assert.deepEqual(overBudget([{ file, bytes: statSync(join(dir, file)).size }]), [])
  }
  const badges = ['badge-image.svg', 'badge-license.svg', 'badge-release.svg']
  const demos = languages.map(({ lang }) => demoFile(lang))
  assert.deepEqual(readdirSync(dir).sort(), [...files, ...demos, ...badges].sort())
})

// The UI's palette: the greys and the accent of ui/src/styles/tokens.css
// (light and dark), without the state colours.
function palette(): Set<string> {
  const css = readFileSync(join(repo, 'ui/src/styles/tokens.css'), 'utf8')
  const out = new Set<string>(['#ffffff'])
  for (const m of css.matchAll(/--color-(?!error|success)[a-z-]+:\s*(#[0-9a-f]{6})/gi)) out.add((m[1] ?? '').toLowerCase())
  return out
}

test('the badges are static SVGs in the UI palette with a generic font and nothing embedded', () => {
  const allowed = palette()
  assert.ok(allowed.has('#4f46e5') && allowed.has('#8b85ff'), 'the palette has both accents')
  const badges = { license: 'Apache-2.0', release: 'v0.3.0', image: 'ghcr.io/riita10069/slidev-spot' }
  for (const [name, value] of Object.entries(badges)) {
    const svg = readFileSync(join(repo, assetsDir, `badge-${name}.svg`), 'utf8')
    assert.match(svg, /^<svg xmlns="http:\/\/www\.w3\.org\/2000\/svg"/, name)
    assert.ok(svg.includes(`>${name}</text>`) && svg.includes(`>${value}</text>`), `${name} says ${name}: ${value}`)
    for (const m of svg.matchAll(/#[0-9a-f]{3,8}\b/gi)) assert.ok(allowed.has(m[0].toLowerCase()), `${name}: ${m[0]} is not in the palette`)
    for (const m of svg.matchAll(/font-family="([^"]*)"/g)) assert.equal(m[1], 'sans-serif', `${name}: a generic font-family`)
    assert.doesNotMatch(svg, /<image|<script|<style|@font-face|href=|url\((?!#)|data:/i, `${name}: nothing embedded or linked`)
    assert.doesNotMatch(svg, /textLength/, `${name}: the text is not squeezed to a width`)
  }
})

// The badges' texts as wide as Chrome sets them (font-size 11, weight 600)
// in DejaVu Sans, the widest of the usual sans-serif fonts (Arial and
// Liberation Sans are about a fifth narrower).
const widest: Record<string, number> = {
  license: 43.4,
  'Apache-2.0': 69.7,
  release: 45.6,
  'v0.3.0': 38.5,
  image: 38,
  'ghcr.io/riita10069/slidev-spot': 182,
}

test('each badge text fits its segment with room to spare, centred in it', () => {
  for (const name of ['license', 'release', 'image']) {
    const svg = readFileSync(join(repo, assetsDir, `badge-${name}.svg`), 'utf8')
    const width = Number(/<svg[^>]* width="(\d+)"/.exec(svg)?.[1])
    assert.match(svg, new RegExp(`viewBox="0 0 ${width} 20"`), `${name}: the viewBox is the width`)
    const rects = [...svg.matchAll(/<rect (?:x="([\d.]+)" )?width="([\d.]+)" height="20" fill=/g)].map((m) => ({ x: Number(m[1] ?? 0), w: Number(m[2]) }))
    const texts = [...svg.matchAll(/<text x="([\d.]+)" y="14">([^<]+)<\/text>/g)].map((m) => ({ x: Number(m[1]), text: m[2] ?? '' }))
    assert.equal(rects.length, 2, `${name}: two segments`)
    assert.equal(texts.length, 2, `${name}: two texts`)
    assert.equal((rects[0]?.w ?? 0) + (rects[1]?.w ?? 0), width, `${name}: the segments fill the badge`)
    rects.forEach((r, i) => {
      const t = texts[i]
      const need = widest[t?.text ?? '']
      assert.ok(need !== undefined, `${name}: ${t?.text} has a measured width`)
      assert.equal(t?.x, r.x + r.w / 2, `${name}: ${t?.text} is centred in its segment`)
      assert.ok(r.w >= need + 8, `${name}: ${t?.text} (${need}px) fits in ${r.w}px with 4px on each side`)
    })
  }
})
