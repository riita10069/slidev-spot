import assert from 'node:assert/strict'
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createServer, type IncomingHttpHeaders } from 'node:http'
import type { AddressInfo } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { gunzipSync } from 'node:zlib'
import { after, test } from 'node:test'
import { main } from '../src/main.ts'

const slides = '---\ntitle: Lumen Analytics\ntags: [sales]\n---\n\n# Lumen Analytics\n'

// A fake server: every request is recorded and answered with the next reply.
interface Recorded {
  method: string | undefined
  url: string | undefined
  headers: IncomingHttpHeaders
  form: FormData | undefined
}
const requests: Recorded[] = []
let reply: { status: number; body: unknown } = { status: 201, body: {} }
const server = createServer(async (req, res) => {
  const chunks: Buffer[] = []
  for await (const c of req) chunks.push(c)
  const raw = Buffer.concat(chunks)
  const form = await new Response(raw, { headers: { 'content-type': req.headers['content-type'] ?? '' } }).formData().catch(() => undefined)
  requests.push({ method: req.method, url: req.url, headers: req.headers, form })
  res.writeHead(reply.status, { 'content-type': 'application/json' })
  res.end(typeof reply.body === 'string' ? reply.body : JSON.stringify(reply.body))
})
await new Promise<void>((r) => server.listen(0, '127.0.0.1', r))
after(() => server.close())
const base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
const root = mkdtempSync(join(tmpdir(), 'spot-cli-'))
after(() => rmSync(root, { recursive: true, force: true }))

function deckDir(name = 'sales-pitch', { built = true } = {}) {
  const dir = join(mkdtempSync(join(root, 'deck-')), name)
  mkdirSync(dir)
  writeFileSync(join(dir, 'slides.md'), slides)
  if (built) {
    mkdirSync(join(dir, 'dist', 'assets'), { recursive: true })
    writeFileSync(join(dir, 'dist', 'index.html'), '<html>')
    writeFileSync(join(dir, 'dist', 'assets', 'app.js'), 'app')
  }
  return dir
}

// request is the i-th recorded request.
function request(i: number): Recorded {
  const r = requests[i]
  assert.ok(r, `no request ${i}`)
  return r
}

// file is the file the request's form sent as key.
function file(r: Recorded, key: string): File {
  const f = r.form?.get(key)
  assert.ok(f instanceof File, `no file ${key}`)
  return f
}

async function run(args: string[], { env = {}, cwd = root }: { env?: Record<string, string>; cwd?: string } = {}) {
  let out = ''
  let err = ''
  const code = await main(args, {
    env: { SLIDEV_SPOT_URL: `${base}/`, SLIDEV_SPOT_TOKEN: 'ssp_test', PATH: '', ...env },
    cwd,
    stdout: { write: (s: string) => (out += s) },
    stderr: { write: (s: string | Uint8Array) => (err += typeof s === 'string' ? s : Buffer.from(s).toString()) },
  })
  return { code, out, err }
}

// slidev writes a stand-in for slidev into a new directory and returns it.
function slidev(script: string): string {
  const bin = mkdtempSync(join(root, 'bin-'))
  writeFileSync(join(bin, 'slidev'), script)
  chmodSync(join(bin, 'slidev'), 0o755)
  return bin
}

const deck = { id: 'd1', name: 'sales-pitch', title: 'Lumen Analytics', tags: ['sales'], url: 'http://spot/decks/d1', updatedAt: '2026-12-01T00:00:00Z' }

// names lists the members of a ustar archive (without PAX headers).
function names(tgz: Buffer): string[] {
  const tar = gunzipSync(tgz)
  const list: string[] = []
  for (let at = 0; at + 512 <= tar.length && tar[at] !== 0; ) {
    const name = tar.subarray(at, at + 100).toString().replace(/\0.*$/s, '')
    const size = parseInt(tar.subarray(at + 124, at + 136).toString(), 8)
    list.push(name)
    at += 512 + Math.ceil(size / 512) * 512
  }
  return list
}

test('publish --prebuilt uploads the build and slides.md with the token', async () => {
  const dir = deckDir()
  requests.length = 0
  reply = { status: 201, body: deck }
  const { code, out, err } = await run(['publish', '--prebuilt', join(dir, 'dist')])
  assert.equal(err, '')
  assert.equal(code, 0)
  assert.equal(out, 'Published "Lumen Analytics" as sales-pitch [sales]\nhttp://spot/decks/d1\n')
  assert.equal(requests.length, 1)
  const r = request(0)
  assert.equal(r.method, 'POST')
  assert.equal(r.url, '/api/decks')
  assert.equal(r.headers.authorization, 'Bearer ssp_test')
  assert.equal(r.form?.get('name'), 'sales-pitch')
  assert.equal(await file(r, 'slides').text(), slides)
  assert.equal(file(r, 'slides').name, 'slides.md')
  const dist = Buffer.from(await file(r, 'dist').arrayBuffer())
  assert.deepEqual(names(dist), ['assets/', 'assets/app.js', 'index.html'])
})

test('publish takes the directory and a name, relative to the working directory', async () => {
  const dir = deckDir('talk')
  requests.length = 0
  reply = { status: 200, body: { ...deck, name: 'my-talk', tags: [] } }
  const { code, out } = await run(['publish', 'talk', '--prebuilt', 'talk/dist', '--name', 'my-talk'], { cwd: join(dir, '..') })
  assert.equal(code, 0)
  assert.equal(out, 'Replaced "Lumen Analytics" as my-talk\nhttp://spot/decks/d1\n')
  assert.equal(request(0).form?.get('name'), 'my-talk')
})

test('publish without --prebuilt builds with the slidev on PATH, without the token', async () => {
  const dir = deckDir('built-here', { built: false })
  // A stand-in for slidev that records its arguments and environment and writes the build.
  const bin = slidev(
    '#!/bin/sh\necho "$@" > args.txt\necho "token=$SLIDEV_SPOT_TOKEN url=$SLIDEV_SPOT_URL" > env.txt\nmkdir -p dist && echo "<html>built" > dist/index.html\necho building\n',
  )
  requests.length = 0
  reply = { status: 201, body: deck }
  const { code, err } = await run(['publish', dir], { env: { PATH: `${bin}:/usr/bin:/bin` } })
  assert.equal(code, 0, err)
  assert.equal(readFileSync(join(dir, 'args.txt'), 'utf8'), 'build slides.md --out dist\n')
  // The deck's build never sees the token.
  assert.equal(readFileSync(join(dir, 'env.txt'), 'utf8'), `token= url=${base}/\n`)
  assert.match(err, /building/)
  assert.equal(request(0).form?.get('name'), 'built-here')
  assert.deepEqual(names(Buffer.from(await file(request(0), 'dist').arrayBuffer())), ['index.html'])
})

test('a failed build publishes nothing', async () => {
  const dir = deckDir('broken', { built: false })
  const bin = slidev('#!/bin/sh\necho "theme not found" >&2\nexit 3\n')
  requests.length = 0
  const { code, err } = await run(['publish', dir], { env: { PATH: `${bin}:/usr/bin:/bin` } })
  assert.equal(code, 1)
  assert.match(err, /theme not found/)
  assert.match(err, /slidev build failed .*exit 3.*--prebuilt/)
  assert.equal(requests.length, 0)
})

test("the server's error is shown with its code", async () => {
  const dir = deckDir()
  reply = { status: 401, body: { error: { code: 'invalid_token', message: 'The token is not valid.' } } }
  const { code, out, err } = await run(['publish', '--prebuilt', join(dir, 'dist')])
  assert.equal(code, 1)
  assert.equal(out, '')
  assert.equal(err, `slidev-spot: ${base} did not publish sales-pitch: The token is not valid. (401 invalid_token)\n`)
})

test('an answer that is not JSON is reported by its status', async () => {
  const dir = deckDir()
  reply = { status: 502, body: '<html>bad gateway' }
  const { code, err } = await run(['publish', '--prebuilt', join(dir, 'dist')])
  assert.equal(code, 1)
  assert.match(err, /did not publish sales-pitch: HTTP 502/)
})

test('missing settings and files stop before any upload', async () => {
  const dir = deckDir()
  requests.length = 0
  let r = await run(['publish', '--prebuilt', join(dir, 'dist')], { env: { SLIDEV_SPOT_URL: '' } })
  assert.equal(r.code, 2)
  assert.match(r.err, /set SLIDEV_SPOT_URL/)
  r = await run(['publish', '--prebuilt', join(dir, 'dist')], { env: { SLIDEV_SPOT_TOKEN: '' } })
  assert.equal(r.code, 2)
  assert.match(r.err, /set SLIDEV_SPOT_TOKEN/)
  r = await run(['publish', join(dir, 'nowhere')])
  assert.equal(r.code, 1)
  assert.match(r.err, /no slides\.md in .*nowhere/)
  r = await run(['publish', dir, '--prebuilt', dir])
  assert.equal(r.code, 1)
  assert.match(r.err, /no index\.html in/)
  assert.equal(requests.length, 0)
})

test('an unreadable slides.md is reported before any build or upload', async () => {
  const dir = deckDir('locked', { built: false })
  const bin = slidev('#!/bin/sh\ntouch built.txt\n')
  chmodSync(join(dir, 'slides.md'), 0o000)
  requests.length = 0
  const r = await run(['publish', dir], { env: { PATH: `${bin}:/usr/bin:/bin` } })
  assert.equal(r.code, 1)
  assert.match(r.err, /^slidev-spot: cannot read .*slides\.md: EACCES/)
  assert.throws(() => readFileSync(join(dir, 'built.txt')))
  assert.equal(requests.length, 0)
})

test('an unreachable server is reported', async () => {
  const dir = deckDir()
  const r = await run(['publish', '--prebuilt', join(dir, 'dist')], { env: { SLIDEV_SPOT_URL: 'http://127.0.0.1:9' } })
  assert.equal(r.code, 1)
  assert.match(r.err, /cannot reach http:\/\/127\.0\.0\.1:9/)
})

test('help, unknown commands and options', async () => {
  let r = await run(['--help'])
  assert.equal(r.code, 0)
  assert.match(r.out, /^Usage: slidev-spot publish/)
  r = await run([])
  assert.equal(r.code, 2)
  assert.match(r.err, /^Usage:/)
  r = await run(['deploy'])
  assert.equal(r.code, 2)
  assert.match(r.err, /unknown command: deploy/)
  r = await run(['publish', '--force'])
  assert.equal(r.code, 2)
  assert.match(r.err, /--force/)
  r = await run(['publish', 'a', 'b'])
  assert.equal(r.code, 2)
})

test('--token is used instead of SLIDEV_SPOT_TOKEN', async () => {
  const dir = deckDir()
  requests.length = 0
  reply = { status: 201, body: deck }
  let r = await run(['publish', '--prebuilt', join(dir, 'dist'), '--token', 'ssp_aiko'])
  assert.equal(r.code, 0, r.err)
  r = await run(['search', '--token', ' ssp_aiko '], { env: { SLIDEV_SPOT_TOKEN: '' } })
  assert.equal(r.code, 1)
  assert.deepEqual(requests.map((x) => x.headers.authorization), ['Bearer ssp_aiko', 'Bearer ssp_aiko'])
})

test('search sends the words and the tag and prints each deck', async () => {
  requests.length = 0
  const found = {
    decks: [
      { ...deck, title: 'Lumen Analytics — 導入のご提案', tags: ['sales', '営業'], snippet: '…Lumen の導入で\n月次の集計が' },
      { ...deck, id: 'd2', title: 'Untagged', tags: [], url: 'http://spot/decks/d2' },
    ],
  }
  reply = { status: 200, body: found }
  const r = await run(['search', '導入', 'Lumen', '--tag', 'sales'])
  assert.equal(r.code, 0, r.err)
  assert.equal(r.err, '')
  assert.equal(requests.length, 1)
  assert.equal(request(0).method, 'GET')
  assert.equal(request(0).headers.authorization, 'Bearer ssp_test')
  const url = new URL(request(0).url ?? '', base)
  assert.equal(url.pathname, '/api/decks')
  assert.equal(url.searchParams.get('q'), '導入 Lumen')
  assert.equal(url.searchParams.get('tag'), 'sales')
  assert.equal(
    r.out,
    'Lumen Analytics — 導入のご提案 [sales, 営業]\n  http://spot/decks/d1\n  …Lumen の導入で\n  月次の集計が\n\nUntagged\n  http://spot/decks/d2\n',
  )
})

test('search with no words or tag lists every deck; none is not a failure', async () => {
  requests.length = 0
  reply = { status: 200, body: { decks: [] } }
  let r = await run(['search'])
  assert.equal(r.code, 0)
  assert.equal(r.out, '')
  assert.equal(r.err, 'slidev-spot: no decks yet\n')
  assert.equal(request(0).url, '/api/decks')
  r = await run(['search', '  ', '--tag', ' '])
  assert.equal(request(1).url, '/api/decks')
  r = await run(['search', 'nothing'])
  assert.equal(r.code, 0)
  assert.equal(r.err, 'slidev-spot: no decks match\n')
})

test("search reports the server's error", async () => {
  reply = { status: 400, body: { error: { code: 'invalid_request', message: 'The search is too long.' } } }
  let r = await run(['search', 'x'])
  assert.equal(r.code, 1)
  assert.equal(r.out, '')
  assert.equal(r.err, `slidev-spot: ${base} did not search: The search is too long. (400 invalid_request)\n`)
  reply = { status: 200, body: '<html>' }
  r = await run(['search'])
  assert.equal(r.code, 1)
  assert.match(r.err, /answered 200 without decks/)
  reply = { status: 200, body: { decks: [deck, null] } }
  r = await run(['search'])
  assert.equal(r.code, 1)
  assert.equal(r.out, '')
  assert.match(r.err, /answered 200 without decks/)
  r = await run(['search'], { env: { SLIDEV_SPOT_URL: 'http://127.0.0.1:9' } })
  assert.equal(r.code, 1)
  assert.match(r.err, /cannot reach http:\/\/127\.0\.0\.1:9/)
})

test("options of the other command are refused", async () => {
  requests.length = 0
  let r = await run(['search', '--prebuilt', 'dist'])
  assert.equal(r.code, 2)
  assert.match(r.err, /^slidev-spot: search takes no --prebuilt/)
  r = await run(['search', '--name', 'x'])
  assert.equal(r.code, 2)
  r = await run(['publish', '--tag', 'sales'])
  assert.equal(r.code, 2)
  assert.match(r.err, /^slidev-spot: publish takes no --tag/)
  assert.equal(requests.length, 0)
})
