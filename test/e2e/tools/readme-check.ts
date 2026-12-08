// The documents, checked as GitHub shows them: every image is a file of the
// repository, within its size budget and with alt text, and every link to a
// file or a heading of the repository lands. Run by node with type stripping,
// without dependencies:
//
//   node readme-check.ts [root]   prints what is wrong with the documents of
//                                 the repository at [root] (default: this
//                                 one) and exits 1, or prints nothing and
//                                 exits 0
//
// What is checked:
//   images  markdown ![alt](src), <img src alt> and <source srcset>: no
//           external or data: image; a local file that exists and is at most
//           stillBudgetBytes, or demoBudgetBytes for a demo-*.webp; alt text
//           on <img> and ![](), not on <source>;
//   links   markdown [text](target), [x]: target, <a href> and <https://...>:
//           a relative path (or a link to this repository on GitHub) that
//           exists, and an anchor that is a heading or an id of its .md file;
//           other URLs are not followed;
//   UI      the links to this repository on GitHub in the sources of ui/src;
//   parity  each pair of `translations`, when both are in the list: the same
//           heading levels in the same order; the same fenced code blocks,
//           byte for byte but for the label text of Mermaid diagrams; the
//           same images, -en- ones as -ja- ones, with Japanese alt text but
//           on the badge-*.svg; the same variables in the configuration
//           table, with the same code in its Default and Required columns.
// The image and link checks do not look at fenced code blocks, inline code
// spans or HTML comments; the parity check compares the fenced blocks.
import { existsSync, readdirSync, readFileSync, realpathSync, statSync } from 'node:fs'
import { join, posix, relative, sep } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

import { parseTable } from './env-table.ts'
import { demoBudgetBytes, stillBudgetBytes } from './readme-assets/matrix.ts'

export const docs: string[] = ['README.md', 'README.ja.md', 'docs/reference.md', 'CONTRIBUTING.md', 'cli/README.md', 'docs/releases/v0.1.0.md', 'docs/releases/v0.2.0.md', 'docs/releases/v0.3.0.md']

export const uiSources = 'ui/src'

// A document and its Japanese translation, with the headings their
// configuration tables follow.
export interface Translation {
  en: string
  ja: string
  enTable: string
  jaTable: string
}

export const translations: Translation[] = [{ en: 'README.md', ja: 'README.ja.md', enTable: '## Configuration', jaTable: '## 設定' }]

export const repoUrl = 'https://github.com/riita10069/slidev-spot'

const blank = (s: string) => s.replace(/[^\n]/g, ' ')

const fence = /^ {0,3}(`{3,}|~{3,})(.*)$/

// markdown with the lines of its fenced code blocks blanked: same lines, same
// offsets.
function unfenced(markdown: string): string {
  let open: string | undefined
  return markdown
    .replace(/\r\n?/g, '\n')
    .split('\n')
    .map((line) => {
      const m = fence.exec(line)
      if (open === undefined) {
        // A ``` fence's info string has no backtick.
        if (m === null || (m[1]!.startsWith('`') && m[2]!.includes('`'))) return line
        open = m[1]!
        return blank(line)
      }
      if (m !== null && m[1]![0] === open[0] && m[1]!.length >= open.length && m[2]!.trim() === '') open = undefined
      return blank(line)
    })
    .join('\n')
}

// A code span (not across a blank line) or an HTML comment, leftmost first.
const codeOrComment = /<!--[\s\S]*?-->|(?<!`)(`+)(?!`)(?:(?!\n[ \t]*\n)[\s\S])*?[^`]\1(?!`)/g

// markdown with its code and comments blanked.
function masked(markdown: string): string {
  return unfenced(markdown).replace(codeOrComment, blank)
}

const lineAt = (text: string, index: number) => text.slice(0, index).split('\n').length

interface Tag {
  name: string
  attrs: Map<string, string>
  index: number
}

function tags(text: string): Tag[] {
  return [...text.matchAll(/<([a-zA-Z][\w-]*)(\s[^>]*)?>/g)].map((m) => ({
    name: m[1]!.toLowerCase(),
    attrs: new Map(
      [...(m[2] ?? '').matchAll(/([^\s=/>"']+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))/g)].map((a) => [
        a[1]!.toLowerCase(),
        a[2] ?? a[3] ?? a[4] ?? '',
      ]),
    ),
    index: m.index,
  }))
}

// The anchor GitHub gives a heading of that text.
export function slug(heading: string): string {
  return heading
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/<[^>]*>/g, '')
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N} _-]/gu, '')
    .replace(/ /g, '-')
}

// Every anchor of the document: its headings, a repeated one with -1, -2,
// ... as GitHub numbers them, and the ids of its HTML elements.
export function anchors(markdown: string): Set<string> {
  const found = new Set<string>()
  const counts = new Map<string, number>()
  for (const line of unfenced(markdown).split('\n')) {
    const m = /^ {0,3}#{1,6}(?:[ \t]+(.*?))?[ \t]*$/.exec(line)
    if (m === null) continue
    const base = slug((m[1] ?? '').replace(/(?:^|[ \t]+)#+$/, ''))
    let anchor = base
    while (found.has(anchor)) {
      const n = (counts.get(base) ?? 0) + 1
      counts.set(base, n)
      anchor = `${base}-${n}`
    }
    found.add(anchor)
  }
  for (const tag of tags(masked(markdown))) {
    const id = tag.attrs.get('id') ?? (tag.name === 'a' ? tag.attrs.get('name') : undefined)
    if (id !== undefined && id !== '') found.add(id)
  }
  return found
}

// An image the document shows. alt is undefined for a <source>, and '' for an
// <img> without one.
export interface Image {
  src: string
  alt: string | undefined
  line: number
}

const markdownImage = /!\[([^\]]*)\]\(\s*<?([^\s<>)]*)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)/g

export function images(markdown: string): Image[] {
  const text = masked(markdown)
  const found: (Image & { index: number })[] = []
  for (const m of text.matchAll(markdownImage)) found.push({ src: m[2]!, alt: m[1]!, line: lineAt(text, m.index), index: m.index })
  for (const tag of tags(text)) {
    const line = lineAt(text, tag.index)
    if (tag.name === 'img') found.push({ src: tag.attrs.get('src') ?? '', alt: tag.attrs.get('alt') ?? '', line, index: tag.index })
    if (tag.name !== 'source') continue
    for (const candidate of (tag.attrs.get('srcset') ?? '').split(',')) {
      const src = candidate.trim().split(/\s+/)[0]
      if (src) found.push({ src, alt: undefined, line, index: tag.index })
    }
  }
  return found.sort((a, b) => a.index - b.index).map(({ src, alt, line }) => ({ src, alt, line }))
}

export interface Link {
  target: string
  line: number
}

const markdownLink = /(?<!!)\[(?:[^[\]]|\[[^[\]]*\])*\]\(\s*<?([^\s<>()]*)>?(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*\)/g
const definition = /^ {0,3}\[(?!\^)[^\]]+\]:[ \t]*<?([^\s>]+)>?/gm
const autolink = /<(https?:\/\/[^\s<>]+)>/gi

export function links(markdown: string): Link[] {
  const text = masked(markdown)
  const found: (Link & { index: number })[] = []
  for (const re of [markdownLink, definition, autolink]) {
    for (const m of text.matchAll(re)) found.push({ target: m[1]!, line: lineAt(text, m.index), index: m.index })
  }
  for (const tag of tags(text)) {
    const href = tag.attrs.get('href')
    if (tag.name === 'a' && href !== undefined) found.push({ target: href, line: lineAt(text, tag.index), index: tag.index })
  }
  return found.sort((a, b) => a.index - b.index).map(({ target, line }) => ({ target, line }))
}

function decode(s: string): string {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}

function split(target: string): { path: string; anchor: string } {
  const hash = target.indexOf('#')
  const path = (hash < 0 ? target : target.slice(0, hash)).replace(/\?.*$/, '')
  return { path: decode(path), anchor: hash < 0 ? '' : decode(target.slice(hash + 1)) }
}

// The root-relative path that path names in a document of dir: from the
// root when it starts with /, as GitHub reads it.
function resolve(dir: string, path: string): string {
  return posix.normalize(path.startsWith('/') ? path.slice(1) || '.' : posix.join(dir, path))
}

const outside = (rel: string) => rel === '..' || rel.startsWith('../')

// The root-relative path#anchor a link to this repository on GitHub names,
// or undefined for a page that is not a file (issues, releases, ...).
function inRepo(url: string): string | undefined {
  const rest = url.slice(repoUrl.length)
  if (/^\/?(?:#|$)/.test(rest)) return `README.md${rest.replace(/^\//, '')}`
  return /^\/(?:blob|tree)\/[^/#?]+\/?(.*)$/.exec(rest)?.[1]
}

function check(root: string, rel: string, anchor: string, what: string): string | undefined {
  if (outside(rel)) return `${what} points outside the repository`
  const full = join(root, rel)
  if (!existsSync(full)) return `${what}: ${rel} does not exist`
  if (anchor === '' || !rel.endsWith('.md') || !statSync(full).isFile()) return undefined
  if (!anchors(readFileSync(full, 'utf8')).has(anchor)) return `${what}: ${rel} has no anchor #${anchor}`
  return undefined
}

// What is wrong with a link to target in the file doc; undefined when it
// lands or is not ours to follow.
function linkProblem(root: string, doc: string, target: string): string | undefined {
  const what = `link ${target}`
  if (target.startsWith(repoUrl)) {
    const ref = inRepo(target)
    if (ref === undefined) return undefined
    const { path, anchor } = split(ref)
    return check(root, posix.normalize(path || '.'), anchor, what)
  }
  if (target === '' || target.startsWith('//') || /^[a-z][a-z\d+.-]*:/i.test(target)) return undefined
  const { path, anchor } = split(target)
  return check(root, path === '' ? doc : resolve(posix.dirname(doc), path), anchor, what)
}

function budgetProblem(rel: string, bytes: number): string | undefined {
  const demo = /^demo-.*\.webp$/.test(posix.basename(rel))
  const budget = demo ? demoBudgetBytes : stillBudgetBytes
  if (bytes <= budget) return undefined
  const [unit, per, digits] = demo ? ['MB', 1e6, 2] : ['KB', 1e3, 1]
  return `${rel} is ${(bytes / per).toFixed(digits)} ${unit} (${bytes} bytes), over the budget of ${budget / per} ${unit}`
}

function imageProblems(root: string, doc: string, image: Image): string[] {
  const what = `image ${image.src}`
  const found: string[] = []
  if (image.alt !== undefined && image.alt.trim() === '') found.push(`${what} has no alt text`)
  if (image.src === '') return [...found, 'an image without a src']
  if (/^data:/i.test(image.src)) return [...found, 'an image in a data: URL: keep it as a file in the repository']
  if (image.src.startsWith('//') || /^[a-z][a-z\d+.-]*:/i.test(image.src)) {
    return [...found, `${what} is an external image: keep it as a file in the repository`]
  }
  const rel = resolve(posix.dirname(doc), split(image.src).path)
  if (outside(rel)) return [...found, `${what} points outside the repository`]
  const full = join(root, rel)
  if (!existsSync(full) || !statSync(full).isFile()) return [...found, `${what}: ${rel} is not a file`]
  const over = budgetProblem(rel, statSync(full).size)
  return over === undefined ? found : [...found, `${what}: ${over}`]
}

const repoLink = new RegExp(repoUrl.replace(/[.*+?^$|()[\]{}\\/]/g, '\\$&') + '[^\\s\'"`<>)]*', 'g')

// The links to this repository on GitHub in the UI sources (not tests or
// stories), with their file and line.
function uiLinks(root: string): { file: string; line: number; url: string }[] {
  let entries
  try {
    entries = readdirSync(join(root, uiSources), { recursive: true, withFileTypes: true })
  } catch {
    return []
  }
  const files = entries
    .filter((e) => e.isFile() && /\.(ts|vue)$/.test(e.name) && !/\.(test|stories)\.ts$/.test(e.name))
    .map((e) => relative(root, join(e.parentPath, e.name)).split(sep).join('/'))
    .sort()
  return files.flatMap((file) => {
    const source = readFileSync(join(root, file), 'utf8')
    return [...source.matchAll(repoLink)].map((m) => ({ file, line: lineAt(source, m.index), url: m[0].replace(/[.,;:]+$/, '') }))
  })
}

export interface Heading {
  level: number
  line: number
  text: string
}

// The ATX headings of the document, not those in fenced code.
export function headings(markdown: string): Heading[] {
  const found: Heading[] = []
  unfenced(markdown)
    .split('\n')
    .forEach((line, k) => {
      const m = /^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$/.exec(line)
      if (m !== null) found.push({ level: m[1]!.length, line: k + 1, text: (m[2] ?? '').replace(/(?:^|[ \t]+)#+$/, '') })
    })
  return found
}

// A fenced code block: its info string, its lines as they are (an indented
// block keeps its indent) and the line of its opening fence.
export interface Fence {
  info: string
  body: string
  line: number
}

// The fenced code blocks of the document, as unfenced() finds them.
export function fences(markdown: string): Fence[] {
  const found: Fence[] = []
  let open: { marker: string; info: string; line: number; lines: string[] } | undefined
  markdown
    .replace(/\r\n?/g, '\n')
    .split('\n')
    .forEach((line, k) => {
      const m = fence.exec(line)
      if (open === undefined) {
        if (m === null || (m[1]!.startsWith('`') && m[2]!.includes('`'))) return
        open = { marker: m[1]!, info: m[2]!.trim(), line: k + 1, lines: [] }
        return
      }
      if (m !== null && m[1]![0] === open.marker[0] && m[1]!.length >= open.marker.length && m[2]!.trim() === '') {
        found.push({ info: open.info, body: open.lines.join('\n'), line: open.line })
        open = undefined
        return
      }
      open.lines.push(line)
    })
  // An unclosed fence runs to the end of the document.
  if (open !== undefined) found.push({ info: open.info, body: open.lines.join('\n'), line: open.line })
  return found
}

// A line of a Mermaid diagram without its label text: the ids, shapes,
// arrows and keywords that are left.
function structureOf(line: string, sequence: boolean): string {
  if (sequence) {
    const participant = /^(participant|actor)\s+(\S+)/.exec(line)
    if (participant !== null) return `${participant[1]} ${participant[2]}`
    const block = /^(loop|alt|else|opt|par|and|critical|option|break|rect|box|title)\b/.exec(line)
    if (block !== null) return block[1]!
    // A message or a note: A->>B: text, Note over A: text.
    const colon = line.indexOf(':')
    return (colon < 0 ? line : line.slice(0, colon)).trim().replace(/\s+/g, ' ')
  }
  const unlabelled = line.replace(/"[^"]*"/g, '""').replace(/\|[^|]*\|/g, '||')
  // The text inside a shape goes; its brackets and quotes stay.
  let out = ''
  let depth = 0
  for (const c of unlabelled) {
    if ('[({'.includes(c)) depth++
    else if ('])}'.includes(c)) depth = Math.max(0, depth - 1)
    else if (depth > 0 && c !== '"') continue
    out += c
  }
  return out.replace(/\s+/g, ' ')
}

// The structure of each line of a Mermaid diagram, with the index of its
// line in body; blank lines and %% comments are left out.
function structure(body: string): { k: number; text: string }[] {
  const lines = body
    .split('\n')
    .map((line, k) => ({ k, line: line.trim() }))
    .filter(({ line }) => line !== '' && !line.startsWith('%%'))
  const sequence = lines[0]?.line.startsWith('sequenceDiagram') ?? false
  return lines.map(({ k, line }) => ({ k, text: structureOf(line, sequence) }))
}

// The Mermaid diagram body with its label text removed, one string per
// non-empty line: a translated diagram has the same structure.
export function mermaidStructure(body: string): string[] {
  return structure(body).map(({ text }) => text)
}

// The image the Japanese document shows for src: -en- is -ja-.
export function jaImage(src: string): string {
  return src.replace(/-en-/g, '-ja-').replace(/-en\.(?=[^./]*$)/, '-ja.')
}

const japanese = /[\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Han}]/u

const isBadge = (src: string) => /^badge-.*\.svg$/.test(posix.basename(split(src).path))

const codeSpans = (cell: string) => [...cell.matchAll(/(`+)(.+?)\1/g)].map((m) => m[2]!.trim())

const variableOf = (cell: string) => cell.replace(/^`(.*)`$/, '$1').trim()

const show = (s: string | undefined) => (s === undefined ? 'nothing' : JSON.stringify(s))

// What the Japanese document of pair is missing or has otherwise than the
// English one, other than its words.
export function parityProblems(pair: Translation, enMarkdown: string, jaMarkdown: string): string[] {
  const { en, ja } = pair
  const found: string[] = []

  const enHeadings = headings(enMarkdown)
  const jaHeadings = headings(jaMarkdown)
  if (enHeadings.length !== jaHeadings.length) found.push(`${ja}: ${jaHeadings.length} headings, but ${en} has ${enHeadings.length}`)
  const h = enHeadings.findIndex((e, i) => i < jaHeadings.length && jaHeadings[i]!.level !== e.level)
  if (h >= 0) {
    const [e, j] = [enHeadings[h]!, jaHeadings[h]!]
    found.push(`${ja}:${j.line}: heading ${h + 1} is level ${j.level} (${j.text}), but ${en}:${e.line} has level ${e.level} (${e.text})`)
  }

  const enFences = fences(enMarkdown)
  const jaFences = fences(jaMarkdown)
  if (enFences.length !== jaFences.length) found.push(`${ja}: ${jaFences.length} code blocks, but ${en} has ${enFences.length}`)
  for (let i = 0; i < Math.min(enFences.length, jaFences.length); i++) {
    const [e, j] = [enFences[i]!, jaFences[i]!]
    const what = `code block ${i + 1}`
    if (e.info !== j.info) {
      found.push(`${ja}:${j.line}: ${what} is \`\`\`${j.info}, but ${en}:${e.line} has \`\`\`${e.info}`)
      continue
    }
    if (e.info === 'mermaid') {
      const [es, js] = [structure(e.body), structure(j.body)]
      let k = 0
      while (k < Math.max(es.length, js.length) && es[k]?.text === js[k]?.text) k++
      if (k === Math.max(es.length, js.length)) continue
      const at = (f: Fence, s: { k: number }[]) => f.line + 1 + (s[k]?.k ?? f.body.split('\n').length)
      found.push(
        `${ja}:${at(j, js)}: ${what}, a Mermaid diagram, has ${show(js[k]?.text)} where ${en}:${at(e, es)} has ${show(es[k]?.text)}`,
      )
      continue
    }
    if (e.body === j.body) continue
    const [el, jl] = [e.body.split('\n'), j.body.split('\n')]
    let k = 0
    while (el[k] === jl[k]) k++
    found.push(`${ja}:${j.line + 1 + k}: ${what} has ${show(jl[k])} where ${en}:${e.line + 1 + k} has ${show(el[k])}: code is not translated`)
  }

  const enImages = images(enMarkdown).map((image) => ({ ...image, src: jaImage(image.src) }))
  const jaImages = images(jaMarkdown)
  const unmatched = [...jaImages]
  for (const image of enImages) {
    const n = unmatched.findIndex((j) => j.src === image.src)
    if (n >= 0) unmatched.splice(n, 1)
    else found.push(`${ja}: no image ${image.src}, which ${en}:${image.line} has`)
  }
  for (const image of unmatched) found.push(`${ja}:${image.line}: image ${image.src} is not in ${en}`)
  if (unmatched.length === 0 && enImages.length === jaImages.length) {
    const i = enImages.findIndex((e, n) => jaImages[n]!.src !== e.src)
    if (i >= 0) found.push(`${ja}:${jaImages[i]!.line}: image ${jaImages[i]!.src} is where ${en}:${enImages[i]!.line} has ${enImages[i]!.src}`)
  }
  for (const image of jaImages) {
    if (image.alt === undefined || image.alt.trim() === '' || isBadge(image.src) || japanese.test(image.alt)) continue
    found.push(`${ja}:${image.line}: image ${image.src} has alt text without Japanese: ${show(image.alt)}`)
  }

  const enTable = parseTable(enMarkdown.replace(/\r\n?/g, '\n'), pair.enTable)
  if (enTable === undefined) return found
  const jaTable = parseTable(jaMarkdown.replace(/\r\n?/g, '\n'), pair.jaTable)
  if (jaTable === undefined) return [...found, `${ja}: no table under ${pair.jaTable}, as ${en} has under ${pair.enTable}`]
  const [er, jr] = [enTable.rows, jaTable.rows]
  if (er.length !== jr.length) found.push(`${ja}, ${pair.jaTable}: ${jr.length} rows, but ${en} has ${er.length}`)
  const r = er.findIndex((e, n) => n < jr.length && variableOf(jr[n]!.cells[0] ?? '') !== variableOf(e.cells[0] ?? ''))
  if (r >= 0) {
    const [e, j] = [er[r]!, jr[r]!]
    found.push(`${ja}:${j.line}: row ${r + 1} is ${variableOf(j.cells[0] ?? '')}, but ${en}:${e.line} has ${variableOf(e.cells[0] ?? '')}`)
  }
  for (let n = 0; n < Math.min(er.length, jr.length); n++) {
    const [e, j] = [er[n]!, jr[n]!]
    const name = variableOf(e.cells[0] ?? '')
    if (variableOf(j.cells[0] ?? '') !== name) continue
    for (const c of [3, 4]) {
      const [ec, jc] = [codeSpans(e.cells[c] ?? ''), codeSpans(j.cells[c] ?? '')]
      if (ec.join('\n') === jc.join('\n')) continue
      const list = (codes: string[]) => (codes.length === 0 ? 'no code' : codes.map((s) => `\`${s}\``).join(', '))
      found.push(`${ja}:${j.line}: ${name}'s ${enTable.header[c] ?? `column ${c + 1}`} has ${list(jc)}, but ${en}:${e.line} has ${list(ec)}`)
    }
  }
  return found
}

// Everything wrong with the documents of the repository at root.
export function problems(root: string, docList: string[] = docs): string[] {
  const found: string[] = []
  const read = new Map<string, string>()
  for (const doc of docList) {
    let markdown: string
    try {
      markdown = readFileSync(join(root, doc), 'utf8')
    } catch {
      found.push(`${doc} is missing`)
      continue
    }
    read.set(doc, markdown)
    for (const image of images(markdown)) {
      for (const p of imageProblems(root, doc, image)) found.push(`${doc}:${image.line}: ${p}`)
    }
    for (const link of links(markdown)) {
      const p = linkProblem(root, doc, link.target)
      if (p !== undefined) found.push(`${doc}:${link.line}: ${p}`)
    }
  }
  for (const pair of translations) {
    const [en, ja] = [read.get(pair.en), read.get(pair.ja)]
    if (en !== undefined && ja !== undefined) found.push(...parityProblems(pair, en, ja))
  }
  for (const { file, line, url } of uiLinks(root)) {
    const p = linkProblem(root, file, url)
    if (p !== undefined) found.push(`${file}:${line}: ${p}`)
  }
  return found
}

export const repoRoot = fileURLToPath(new URL('../../..', import.meta.url))

if (process.argv[1] !== undefined && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  const found = problems(process.argv[2] ?? repoRoot)
  for (const p of found) console.log(p)
  process.exit(found.length === 0 ? 0 : 1)
}
