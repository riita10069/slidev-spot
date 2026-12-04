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
//   UI      the links to this repository on GitHub in the sources of ui/src.
// Fenced code blocks, inline code spans and HTML comments are not looked at.
import { existsSync, readdirSync, readFileSync, realpathSync, statSync } from 'node:fs'
import { join, posix, relative, sep } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

import { demoBudgetBytes, stillBudgetBytes } from './readme-assets/matrix.ts'

export const docs: string[] = ['README.md', 'README.ja.md', 'docs/reference.md', 'CONTRIBUTING.md', 'cli/README.md', 'docs/releases/v0.1.0.md']

export const uiSources = 'ui/src'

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

// Everything wrong with the documents of the repository at root.
export function problems(root: string, docList: string[] = docs): string[] {
  const found: string[] = []
  for (const doc of docList) {
    let markdown: string
    try {
      markdown = readFileSync(join(root, doc), 'utf8')
    } catch {
      found.push(`${doc} is missing`)
      continue
    }
    for (const image of images(markdown)) {
      for (const p of imageProblems(root, doc, image)) found.push(`${doc}:${image.line}: ${p}`)
    }
    for (const link of links(markdown)) {
      const p = linkProblem(root, doc, link.target)
      if (p !== undefined) found.push(`${doc}:${link.line}: ${p}`)
    }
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
