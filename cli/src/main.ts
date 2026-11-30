// The slidev-spot command line. Two commands: publish, which builds a deck
// with `slidev build` (unless --prebuilt names a build) and uploads the SPA
// and its slides.md as a pair to POST /api/decks, and search, which lists the
// decks GET /api/decks finds. Both talk to the server in SLIDEV_SPOT_URL with
// the personal API token in --token or SLIDEV_SPOT_TOKEN.
import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, statSync } from 'node:fs'
import { basename, delimiter, dirname, join, resolve } from 'node:path'
import { parseArgs } from 'node:util'
import { tarGz } from './tar.ts'

// IO is what main reads and writes instead of the process's own, so tests can
// run it in-process.
export interface IO {
  env: Record<string, string | undefined>
  cwd: string
  stdout: { write(text: string): unknown }
  stderr: { write(text: string | Uint8Array): unknown }
}

type Fail = (code: number, message: string) => number

// Fields is a JSON object from the server, read one field at a time; an
// answer that is not an object reads as one without fields.
type Fields = { readonly [key: string]: unknown }

// Answer is the server's reply to one request, or the line to show when the
// server could not be reached.
type Answer = { unreachable: string } | { unreachable?: undefined; response: Response; body: Fields }

export const usage = `Usage: slidev-spot publish [<dir>] [--prebuilt <dist>] [--name <name>] [--token <token>]
       slidev-spot search [<words>...] [--tag <tag>] [--token <token>]

publish builds the deck in <dir> (default: the current directory) with
\`slidev build\` and publishes the build and <dir>/slides.md to a slidev-spot
server. Publishing a name you already used replaces that deck.

  --prebuilt <dist>  publish this build of the deck instead of building it;
                     <dir> then defaults to the directory that holds <dist>
  --name <name>      the deck's name (default: the name of <dir>)

search lists the decks you can see that contain every word (in the title,
the text of slides.md or the tags) and, with --tag, have that tag: the
title and tags, the deck's address, and the text around the first match.
With neither, it lists all of them, the latest updated first.

  --tag <tag>        only the decks with this tag

  --token <token>    the personal API token to use instead of
                     SLIDEV_SPOT_TOKEN (it then shows in the process list)

Environment:
  SLIDEV_SPOT_URL    the server, such as https://spot.example.com
  SLIDEV_SPOT_TOKEN  a personal API token (Settings > API tokens on the server)
`

// main runs the command line args and returns the exit code: 0 when it
// worked, 1 when it failed, 2 for a wrong command line. The result goes to
// io.stdout, everything else (the build's output too) to io.stderr.
export async function main(args: string[], io: IO): Promise<number> {
  const fail: Fail = (code, message) => {
    io.stderr.write(`slidev-spot: ${message}\n`)
    return code
  }
  let parsed
  try {
    parsed = parseArgs({
      args,
      allowPositionals: true,
      options: {
        prebuilt: { type: 'string' },
        name: { type: 'string' },
        tag: { type: 'string' },
        token: { type: 'string' },
        help: { type: 'boolean', short: 'h' },
      },
    })
  } catch (err) {
    io.stderr.write(`slidev-spot: ${message(err)}\n\n${usage}`)
    return 2
  }
  const [command, ...rest] = parsed.positionals
  if (parsed.values.help || command === 'help') {
    io.stdout.write(usage)
    return 0
  }
  if (command !== 'publish' && command !== 'search') {
    io.stderr.write(`${command === undefined ? '' : `slidev-spot: unknown command: ${command}\n\n`}${usage}`)
    return 2
  }
  const misplaced: ('tag' | 'prebuilt' | 'name')[] = command === 'publish' ? ['tag'] : ['prebuilt', 'name']
  const wrong = misplaced.find((o) => parsed.values[o] !== undefined)
  if (wrong !== undefined || (command === 'publish' && rest.length > 1)) {
    const why = wrong === undefined ? '' : `slidev-spot: ${command} takes no --${wrong}\n\n`
    io.stderr.write(`${why}${usage}`)
    return 2
  }
  const server = (io.env.SLIDEV_SPOT_URL ?? '').trim().replace(/\/+$/, '')
  const token = (parsed.values.token ?? io.env.SLIDEV_SPOT_TOKEN ?? '').trim()
  if (server === '') return fail(2, 'set SLIDEV_SPOT_URL to the server, such as https://spot.example.com')
  if (token === '') return fail(2, 'set SLIDEV_SPOT_TOKEN (or pass --token) to a personal API token from Settings on the server')
  if (command === 'search') return search(server, token, rest.join(' '), parsed.values.tag ?? '', io, fail)

  const prebuilt = parsed.values.prebuilt === undefined ? undefined : resolve(io.cwd, parsed.values.prebuilt)
  const dir = resolve(io.cwd, rest[0] ?? (prebuilt === undefined ? '.' : dirname(prebuilt)))
  const name = parsed.values.name ?? basename(dir)
  const slidesPath = join(dir, 'slides.md')
  if (!isFile(slidesPath)) return fail(1, `no slides.md in ${dir}`)
  let slides
  try {
    slides = readFileSync(slidesPath)
  } catch (err) {
    return fail(1, `cannot read ${slidesPath}: ${message(err)}`)
  }

  let dist = prebuilt
  if (dist === undefined) {
    dist = join(dir, 'dist')
    const built = build(dir, io)
    if (built !== undefined) return fail(1, built)
  }
  if (!isFile(join(dist, 'index.html'))) return fail(1, `no index.html in ${dist}; is it the output of slidev build?`)

  let archive
  try {
    archive = tarGz(dist)
  } catch (err) {
    return fail(1, `cannot pack ${dist}: ${message(err)}`)
  }
  const form = new FormData()
  form.append('name', name)
  form.append('slides', new Blob([slides], { type: 'text/markdown' }), 'slides.md')
  form.append('dist', new Blob([archive], { type: 'application/gzip' }), 'dist.tgz')

  const answer = await call(server, token, '/api/decks', { method: 'POST', body: form })
  if (answer.unreachable !== undefined) return fail(1, answer.unreachable)
  const { response, body } = answer
  if (!response.ok) return fail(1, `${server} did not publish ${name}: ${detail(answer)}`)
  if (typeof body.url !== 'string') return fail(1, `${server} answered ${response.status} without a deck`)
  const verb = response.status === 201 ? 'Published' : 'Replaced'
  io.stdout.write(`${verb} "${String(body.title)}" as ${String(body.name)}${tagsOf(body)}\n${body.url}\n`)
  return 0
}

// search prints the decks the server finds for the words and the tag, or
// all of the token's decks when both are empty: per deck its title (with
// its tags in brackets), the address of its page and, when the server gave
// one, the snippet, indented; a blank line between decks. No decks prints
// nothing on stdout and a line on stderr, and is still a success.
async function search(server: string, token: string, words: string, tag: string, io: IO, fail: Fail): Promise<number> {
  const query = new URLSearchParams()
  if (words.trim() !== '') query.set('q', words)
  if (tag.trim() !== '') query.set('tag', tag)
  const path = query.size === 0 ? '/api/decks' : `/api/decks?${query}`
  const answer = await call(server, token, path, { method: 'GET' })
  if (answer.unreachable !== undefined) return fail(1, answer.unreachable)
  const { response, body } = answer
  if (!response.ok) return fail(1, `${server} did not search: ${detail(answer)}`)
  const decks: unknown = body.decks
  if (!Array.isArray(decks) || decks.some((d) => typeof d !== 'object' || d === null)) {
    return fail(1, `${server} answered ${response.status} without decks`)
  }
  if (decks.length === 0) {
    io.stderr.write(`slidev-spot: ${query.size === 0 ? 'no decks yet' : 'no decks match'}\n`)
    return 0
  }
  const blocks = decks.map((item: unknown) => {
    const d = fieldsOf(item)
    const lines = [`${String(d.title)}${tagsOf(d)}`, `  ${String(d.url)}`]
    if (typeof d.snippet === 'string' && d.snippet !== '') lines.push(...d.snippet.split('\n').map((l) => `  ${l}`.trimEnd()))
    return lines.join('\n')
  })
  io.stdout.write(`${blocks.join('\n\n')}\n`)
  return 0
}

// call sends one request with the token and reads the JSON answer:
// {response, body} (body without fields when it is not a JSON object), or
// {unreachable} with the line to show when the server cannot be reached.
async function call(server: string, token: string, path: string, init: RequestInit): Promise<Answer> {
  let response: Response
  try {
    response = await fetch(`${server}${path}`, { ...init, headers: { authorization: `Bearer ${token}` } })
  } catch (err) {
    const why = err instanceof Error ? fieldsOf(err.cause).message : undefined
    return { unreachable: `cannot reach ${server}: ${typeof why === 'string' ? why : message(err)}` }
  }
  const text = await response.text()
  let body: unknown
  try {
    body = JSON.parse(text)
  } catch {
    body = undefined
  }
  return { response, body: fieldsOf(body) }
}

// detail is the server's error message and code, or the HTTP status.
function detail({ response, body }: { response: Response; body: Fields }): string {
  const error = fieldsOf(body.error)
  return error.message === undefined ? `HTTP ${response.status}` : `${String(error.message)} (${response.status} ${String(error.code)})`
}

// tagsOf is a deck's tags as " [a, b]", or "" when it has none.
function tagsOf(deck: Fields): string {
  return Array.isArray(deck.tags) && deck.tags.length > 0 ? ` [${deck.tags.join(', ')}]` : ''
}

function fieldsOf(value: unknown): Fields {
  return typeof value === 'object' && value !== null ? (value as Fields) : {}
}

function message(err: unknown): string {
  if (err instanceof Error) return err.message
  const m = fieldsOf(err).message
  return typeof m === 'string' ? m : String(err)
}

// build runs `slidev build` in dir into dir/dist and returns why it failed,
// or undefined. It uses the deck's own Slidev (node_modules/.bin in dir or
// above), else a slidev on PATH, else `npx @slidev/cli`. The build runs the
// deck's and its theme's code, so it gets the environment without the token.
function build(dir: string, io: IO): string | undefined {
  const { SLIDEV_SPOT_TOKEN: _token, ...env } = io.env
  const bin = findSlidev(dir, io.env)
  const [command, ...pre]: [string, ...string[]] = bin ?? ['npx', '--yes', '@slidev/cli']
  io.stderr.write(`slidev-spot: building ${dir} with ${[command, ...pre].join(' ')} build\n`)
  const inherit = io.stderr === process.stderr
  const run = spawnSync(command, [...pre, 'build', 'slides.md', '--out', 'dist'], {
    cwd: dir,
    env,
    stdio: ['ignore', inherit ? 2 : 'pipe', inherit ? 2 : 'pipe'],
    shell: process.platform === 'win32',
  })
  if (run.stdout) io.stderr.write(run.stdout)
  if (run.stderr) io.stderr.write(run.stderr)
  if (run.error !== undefined) return `cannot run ${command}: ${run.error.message}`
  if (run.status !== 0) return `slidev build failed in ${dir} (exit ${run.status ?? run.signal}); fix the deck, or pass --prebuilt <dist>`
  return undefined
}

function findSlidev(dir: string, env: IO['env']): [string] | undefined {
  const exe = process.platform === 'win32' ? 'slidev.cmd' : 'slidev'
  for (let d = dir; ; d = dirname(d)) {
    const local = join(d, 'node_modules', '.bin', exe)
    if (existsSync(local)) return [local]
    if (dirname(d) === d) break
  }
  for (const d of (env.PATH ?? '').split(delimiter)) {
    if (d !== '' && isFile(join(d, exe))) return [join(d, exe)]
  }
  return undefined
}

function isFile(path: string): boolean {
  try {
    return statSync(path).isFile()
  } catch {
    return false
  }
}
