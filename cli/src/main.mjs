// The slidev-spot command line. One command: publish, which builds a deck with
// `slidev build` (unless --prebuilt names a build) and uploads the SPA and its
// slides.md as a pair to POST /api/decks of the server in SLIDEV_SPOT_URL,
// with the personal API token in SLIDEV_SPOT_TOKEN.
import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync, statSync } from 'node:fs'
import { basename, delimiter, dirname, join, resolve } from 'node:path'
import { parseArgs } from 'node:util'
import { tarGz } from './tar.mjs'

export const usage = `Usage: slidev-spot publish [<dir>] [--prebuilt <dist>] [--name <name>]

Builds the deck in <dir> (default: the current directory) with \`slidev build\`
and publishes the build and <dir>/slides.md to a slidev-spot server. Publishing
a name you already used replaces that deck.

  --prebuilt <dist>  publish this build of the deck instead of building it;
                     <dir> then defaults to the directory that holds <dist>
  --name <name>      the deck's name (default: the name of <dir>)

Environment:
  SLIDEV_SPOT_URL    the server, such as https://spot.example.com
  SLIDEV_SPOT_TOKEN  a personal API token (Settings > API tokens on the server)
`

// main runs the command line args and returns the exit code: 0 when it
// worked, 1 when it failed, 2 for a wrong command line. The result goes to
// io.stdout, everything else (the build's output too) to io.stderr.
export async function main(args, io) {
  const fail = (code, message) => {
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
        help: { type: 'boolean', short: 'h' },
      },
    })
  } catch (err) {
    io.stderr.write(`slidev-spot: ${err.message}\n\n${usage}`)
    return 2
  }
  const [command, ...rest] = parsed.positionals
  if (parsed.values.help || command === 'help') {
    io.stdout.write(usage)
    return 0
  }
  if (command !== 'publish' || rest.length > 1) {
    io.stderr.write(`${command === undefined || command === 'publish' ? '' : `slidev-spot: unknown command: ${command}\n\n`}${usage}`)
    return 2
  }
  const server = (io.env.SLIDEV_SPOT_URL ?? '').trim().replace(/\/+$/, '')
  const token = (io.env.SLIDEV_SPOT_TOKEN ?? '').trim()
  if (server === '') return fail(2, 'set SLIDEV_SPOT_URL to the server, such as https://spot.example.com')
  if (token === '') return fail(2, 'set SLIDEV_SPOT_TOKEN to a personal API token from Settings on the server')

  const prebuilt = parsed.values.prebuilt === undefined ? undefined : resolve(io.cwd, parsed.values.prebuilt)
  const dir = resolve(io.cwd, rest[0] ?? (prebuilt === undefined ? '.' : dirname(prebuilt)))
  const name = parsed.values.name ?? basename(dir)
  const slidesPath = join(dir, 'slides.md')
  if (!isFile(slidesPath)) return fail(1, `no slides.md in ${dir}`)
  let slides
  try {
    slides = readFileSync(slidesPath)
  } catch (err) {
    return fail(1, `cannot read ${slidesPath}: ${err.message}`)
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
    return fail(1, `cannot pack ${dist}: ${err.message}`)
  }
  const form = new FormData()
  form.append('name', name)
  form.append('slides', new Blob([slides], { type: 'text/markdown' }), 'slides.md')
  form.append('dist', new Blob([archive], { type: 'application/gzip' }), 'dist.tgz')

  let response
  try {
    response = await fetch(`${server}/api/decks`, {
      method: 'POST',
      headers: { authorization: `Bearer ${token}` },
      body: form,
    })
  } catch (err) {
    return fail(1, `cannot reach ${server}: ${err.cause?.message ?? err.message}`)
  }
  const text = await response.text()
  let body
  try {
    body = JSON.parse(text)
  } catch {
    body = undefined
  }
  if (!response.ok) {
    const error = body?.error
    const detail = error?.message === undefined ? `HTTP ${response.status}` : `${error.message} (${response.status} ${error.code})`
    return fail(1, `${server} did not publish ${name}: ${detail}`)
  }
  if (typeof body?.url !== 'string') return fail(1, `${server} answered ${response.status} without a deck`)
  const verb = response.status === 201 ? 'Published' : 'Replaced'
  const tags = Array.isArray(body.tags) && body.tags.length > 0 ? ` [${body.tags.join(', ')}]` : ''
  io.stdout.write(`${verb} "${body.title}" as ${body.name}${tags}\n${body.url}\n`)
  return 0
}

// build runs `slidev build` in dir into dir/dist and returns why it failed,
// or undefined. It uses the deck's own Slidev (node_modules/.bin in dir or
// above), else a slidev on PATH, else `npx @slidev/cli`. The build runs the
// deck's and its theme's code, so it gets the environment without the token.
function build(dir, io) {
  const { SLIDEV_SPOT_TOKEN: _token, ...env } = io.env
  const bin = findSlidev(dir, io.env)
  const [command, ...pre] = bin ?? ['npx', '--yes', '@slidev/cli']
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

function findSlidev(dir, env) {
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

function isFile(path) {
  try {
    return statSync(path).isFile()
  } catch {
    return false
  }
}
