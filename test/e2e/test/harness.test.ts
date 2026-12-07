import assert from 'node:assert/strict'
import { test } from 'node:test'

import { spawn, spawnSync } from 'node:child_process'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'
import { chmodSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

import { chromePaths, findChrome, screenshotName } from '../harness/browser.ts'
import { contextEnv, contextFrom, tokenCommand, type Context } from '../harness/context.ts'
import { image, launch, needDocker, parseLedger, repo, skipBuild, sweep } from '../harness/launch.ts'
import { leaks, masked } from '../harness/leak.ts'
import { errorMessage, resultOf } from '../harness/reporter.ts'
import { parseImageSize, parseRecorded, parseResults, passed, summaryMarkdown, tally, type Measurements } from '../harness/report.ts'

const binary: Context = {
  target: 'binary',
  appUrl: 'http://localhost:4100',
  decksUrl: 'http://localhost:4101',
  admin: { username: 'admin', password: 'pw-123456' },
  idp: { issuer: 'http://127.0.0.1:4180', clientId: 'c' },
  outDir: '/tmp/out',
  bin: '/repo/bin/slidev-spot',
  dataDir: '/tmp/data',
}

test('the context goes through the environment and back', () => {
  assert.deepEqual(contextFrom(contextEnv(binary)), binary)
  const image: Context = { ...binary, target: 'image', container: 'c1' }
  delete image.bin
  delete image.dataDir
  assert.deepEqual(contextFrom(contextEnv(image)), image)
  assert.throws(() => contextFrom({}), /E2E_TARGET is not set: run the end-to-end tests with make e2e/)
  assert.throws(() => contextFrom({ ...contextEnv(binary), E2E_TARGET: 'vm' }), /must be image or binary/)
})

test('token create runs in the container or against the DATA_DIR', () => {
  assert.deepEqual(tokenCommand(binary, { user: 'ben', name: 'e2e' }), {
    file: '/repo/bin/slidev-spot',
    args: ['token', 'create', '--user', 'ben', '--name', 'e2e'],
    env: { DATA_DIR: '/tmp/data' },
  })
  assert.deepEqual(tokenCommand({ ...binary, target: 'image', container: 'c1' }, { user: 'ben', name: 'e2e', account: 'sso' }), {
    file: 'docker',
    args: ['exec', 'c1', '/slidev-spot', 'token', 'create', '--user', 'ben', '--name', 'e2e', '--sso'],
  })
})

test('Chrome comes from CHROME_PATH, else the first system path that exists', () => {
  assert.equal(findChrome({ CHROME_PATH: '/opt/chrome' }, () => true), '/opt/chrome')
  assert.equal(findChrome({}, (p) => p === '/usr/bin/chromium'), '/usr/bin/chromium')
  assert.equal(findChrome({}, () => true), chromePaths[0])
  assert.equal(findChrome({ CHROME_PATH: '' }, () => false), undefined)
})

test('screenshot names keep only safe characters', () => {
  assert.equal(screenshotName('a wrong password / shows "an" error'), 'a-wrong-password-shows-an-error.png')
  assert.equal(screenshotName('***'), 'test.png')
})

test('make -s image-size lines parse as image or contents', () => {
  assert.deepEqual(parseImageSize('31.4MB image\n'), { mb: 31.4, of: 'image' })
  assert.deepEqual(parseImageSize('28MB contents'), { mb: 28, of: 'contents' })
  assert.equal(parseImageSize('docker: not found'), null)
})

test('E2E_SKIP_BUILD is 1 to skip the build, unset or empty to build, nothing else', () => {
  assert.equal(skipBuild({ E2E_SKIP_BUILD: '1' }), true)
  assert.equal(skipBuild({}), false)
  assert.equal(skipBuild({ E2E_SKIP_BUILD: '' }), false)
  for (const value of ['0', 'true', 'yes', ' 1']) assert.throws(() => skipBuild({ E2E_SKIP_BUILD: value }), /E2E_SKIP_BUILD must be 1 or empty/)
})

test('the image target stops at once, naming E2E_TARGET=binary, when docker is not reachable', async (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'e2e-docker-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const docker = (status: number) => {
    writeFileSync(join(dir, 'docker'), `#!/bin/sh\n[ "$1" = info ] || exit 99\nexit ${status}\n`)
    chmodSync(join(dir, 'docker'), 0o755)
  }
  const env = { ...process.env, PATH: `${dir}:${process.env.PATH}` }
  docker(0)
  await needDocker(env)
  docker(1)
  await assert.rejects(needDocker(env), /needs docker, but it is not reachable \(docker info: exit 1\).*make e2e E2E_TARGET=binary/)
  // No docker at all: spawn fails (exec reports it as a negative exit code).
  await assert.rejects(needDocker({ ...process.env, PATH: dir.replace(/$/, '-missing') }), /needs docker, but it is not reachable \(docker is not installed\)/)
})

test('the image publishes its ports on loopback only, and localhost reaches them', async (t) => {
  // A docker on PATH that notes its arguments and says the container runs;
  // /healthz answers on 127.0.0.1 only, as a port published on loopback does.
  const dir = mkdtempSync(join(tmpdir(), 'e2e-docker-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const calls = join(dir, 'calls')
  writeFileSync(join(dir, 'docker'), `#!/bin/sh\necho "$*" >> '${calls}'\n[ "$1" = inspect ] && echo true\nexit 0\n`)
  chmodSync(join(dir, 'docker'), 0o755)
  const path = process.env.PATH
  process.env.PATH = `${dir}:${path}`
  t.after(() => { process.env.PATH = path })
  const server = createServer((_req, res) => res.end('ok'))
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  t.after(() => server.close())
  const app = (server.address() as AddressInfo).port
  const launched = await launch({
    target: 'image',
    admin: { username: 'admin', password: 'secret' },
    logFile: join(dir, 'log'),
    ledger: join(dir, 'ledger'),
    ports: { app, decks: app + 1 },
  })
  assert.equal(launched.site.appUrl, `http://localhost:${app}`)
  await launched.stop()
  const run = readFileSync(calls, 'utf8').split('\n').find((l) => l.startsWith('run '))
  assert.ok(run, 'docker run was called')
  assert.match(run, new RegExp(` -p 127\\.0\\.0\\.1:${app}:3000 -p 127\\.0\\.0\\.1:${app + 1}:3001 `))
})

test('make image-size with E2E_SKIP_BUILD=1 measures the image there without building it', (t) => {
  // A docker on PATH that notes its arguments: info works (unless down), image inspect
  // prints a size when the image exists, anything else fails.
  const dir = mkdtempSync(join(tmpdir(), 'e2e-docker-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const calls = join(dir, 'calls')
  writeFileSync(
    join(dir, 'docker'),
    [
      '#!/bin/sh',
      `echo "$*" >> '${calls}'`,
      'case "$1 $2" in',
      `  "info "*) [ -f '${dir}/down' ] && exit 1; exit 0 ;;`,
      `  "image inspect") [ -f '${dir}/exists' ] && echo 123456789 && exit 0; echo "no such image" >&2; exit 1 ;;`,
      '  *) echo "unexpected docker $*" >&2; exit 1 ;;',
      'esac',
      '',
    ].join('\n'),
  )
  chmodSync(join(dir, 'docker'), 0o755)
  const env = { ...process.env, PATH: `${dir}:${process.env.PATH}`, E2E_SKIP_BUILD: '1', MAKEFLAGS: '' }
  const size = (e: NodeJS.ProcessEnv) => spawnSync('make', ['-s', 'image-size'], { cwd: repo, env: e, encoding: 'utf8' })

  writeFileSync(join(dir, 'exists'), '')
  const found = size(env)
  assert.equal(found.status, 0, found.stderr)
  assert.equal(found.stdout, '123.5MB image\n')
  assert.deepEqual(readFileSync(calls, 'utf8').trim().split('\n'), ['info', `image inspect -f {{.Size}} ${image}`])

  rmSync(join(dir, 'exists'))
  const missing = size(env)
  assert.notEqual(missing.status, 0)
  assert.equal(missing.stdout, '')
  assert.match(missing.stderr, /no such image/)
  assert.doesNotMatch(readFileSync(calls, 'utf8'), /^build/m)

  // No docker daemon: it fails rather than build bin/slidev-spot.
  writeFileSync(join(dir, 'down'), '')
  const noDocker = size(env)
  assert.notEqual(noDocker.status, 0)
  assert.equal(noDocker.stdout, '')
  assert.match(noDocker.stderr, /docker is not reachable/)
})

test('the reporter keeps tests, not suites, with the message of a failure', () => {
  const details = (extra: object = {}) => ({ duration_ms: 1500, type: 'test', ...extra })
  assert.deepEqual(resultOf('test:pass', { name: 'ok', file: '/s.ts', details: details() }), {
    status: 'pass',
    name: 'ok',
    file: '/s.ts',
    seconds: 1.5,
  })
  assert.equal(resultOf('test:pass', { name: 's', details: details({ type: 'suite' }) }), null)
  assert.equal(resultOf('test:start', { name: 's', details: details() }), null)
  assert.equal(resultOf('test:pass', { name: 'x', skip: true, details: details() })?.status, 'skip')
  const failure = Object.assign(new Error('test failed'), { cause: new Error('expected 200') })
  assert.deepEqual(resultOf('test:fail', { name: 'bad', details: details({ error: failure }) }), {
    status: 'fail',
    name: 'bad',
    seconds: 1.5,
    error: 'expected 200',
  })
  assert.equal(errorMessage({ message: 'plain' }), 'plain')
  assert.equal(errorMessage('a string'), 'a string')
})

const measurements = (extra: Partial<Measurements> = {}): Measurements => ({
  target: 'binary',
  started_at: '2026-01-01T00:00:00.000Z',
  startup_seconds: 0.432,
  deck_open_seconds: 1.234,
  image_size: { mb: 30.1, of: 'contents' },
  tests: { passed: 3, failed: 0, skipped: 0 },
  duration_seconds: 12.34,
  failures: [],
  errors: [],
  ...extra,
})

test('results are tallied and a run passes only with tests and no failure', () => {
  const results = parseResults('{"status":"pass","name":"a","seconds":1}\nnot json\n{"status":"fail","name":"b","seconds":2,"error":"x"}\n\n')
  assert.deepEqual(tally(results), { passed: 1, failed: 1, skipped: 0 })
  assert.equal(passed(measurements()), true)
  assert.equal(passed(measurements({ tests: { passed: 0, failed: 0, skipped: 2 } })), false)
  assert.equal(passed(measurements({ tests: { passed: 2, failed: 1, skipped: 0 } })), false)
  assert.equal(passed(measurements({ errors: ['make build failed'] })), false)
})

test('the summary shows the measurements and names failures and errors', () => {
  const ok = summaryMarkdown(measurements())
  assert.match(ok, /^### End-to-end tests \(binary\): passed\n/)
  assert.match(ok, /\| Tests \| 3 passed, 0 failed, 0 skipped \|/)
  assert.match(ok, /\| Startup \(launch to first 200 of \/healthz\) \| 0\.43 s \|/)
  assert.match(ok, /\| Image size \| 30\.1 MB \(contents\) \|/)
  assert.match(ok, /\| Deck open \(navigation to the deck's content in its frame\) \| 1\.23 s \|/)
  assert.doesNotMatch(ok, /Failed tests|Errors/)

  const bad = summaryMarkdown(
    measurements({
      startup_seconds: null,
      deck_open_seconds: null,
      image_size: null,
      tests: { passed: 1, failed: 1, skipped: 0 },
      failures: [{ name: 'a | b', file: 'suite/smoke.test.ts', error: 'expected\n200' }],
      errors: ['docker run failed'],
    }),
  )
  assert.match(bad, /: failed\n/)
  assert.match(bad, /\| did not start \|/)
  assert.match(bad, /\| Image size \| not measured \|/)
  assert.match(bad, /\| Deck open [^\n]*\| not measured \|/)
  assert.match(bad, /- docker run failed/)
  assert.match(bad, /\| a \\\| b \| suite\/smoke\.test\.ts \| expected \|/)
})

test('recorded measurements parse, the later line of a name winning', () => {
  const jsonl = '{"name":"deck_open_seconds","value":2.5}\nnot json\n{"name":"x","value":"1"}\n{"name":"deck_open_seconds","value":1.25}\n\n'
  assert.deepEqual(parseRecorded(jsonl), { deck_open_seconds: 1.25 })
})

test('leaks finds secrets in any case, but not the values the caller supplied', () => {
  const secrets = ['Merger plan mp12', 'cw34', 'deadbeef00112233']
  assert.deepEqual(leaks('nothing here', secrets), [])
  assert.deepEqual(leaks('<h1>MERGER PLAN MP12</h1>', secrets), ['Merger plan mp12'])
  assert.deepEqual(leaks('/decks/deadbeef00112233 not found', secrets, ['deadbeef00112233']), [])
  assert.deepEqual(leaks('/signin?next=%2F%3Fq%3Dcw34 cw34!', secrets, ['cw34']), [])
  assert.deepEqual(leaks('cw34 and deadbeef00112233', secrets, ['cw34']), ['deadbeef00112233'])
})

test('masked makes two answers about different supplied values comparable', () => {
  assert.equal(masked('/signin?next=%2Fdecks%2Fa%20b', 'a b'), masked('/signin?next=%2Fdecks%2Fzz', 'zz'))
  assert.equal(masked('no deck a.b here', 'a.b'), 'no deck <supplied> here')
  assert.equal(masked('axb', 'a.b'), 'axb', 'a value is matched literally')
  assert.equal(masked('kept', ''), 'kept')
})

test('the ledger parses, skipping lines cut short', () => {
  const container = { container: 'slidev-spot-e2e-1', volume: 'slidev-spot-e2e-1' }
  const binary = { pid: 12, bin: '/repo/bin/slidev-spot', dataDir: '/tmp/d' }
  assert.deepEqual(parseLedger(`${JSON.stringify(container)}\n${JSON.stringify(binary)}\n{"pid":12\n{"other":true}\n\n`), [container, binary])
})

test('a sweep stops a process still running its binary, spares other processes and removes the data', async (t) => {
  if (!existsSync('/proc/self/cmdline')) return t.skip('no /proc')
  const dir = mkdtempSync(join(tmpdir(), 'e2e-ledger-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const [spared, stopped] = [mkdtempSync(join(dir, 'spared-')), mkdtempSync(join(dir, 'stopped-'))]
  const sleeper = spawn('/bin/sleep', ['30'], { stdio: 'ignore' })
  const ended = new Promise<NodeJS.Signals | null>((r) => sleeper.on('close', (_code, signal) => r(signal)))
  const ledger = join(dir, 'launched.jsonl')
  writeFileSync(
    ledger,
    [
      // This test's own process, which does not run that binary.
      { pid: process.pid, bin: '/nonexistent/slidev-spot', dataDir: spared },
      { pid: sleeper.pid, bin: '/bin/sleep', dataDir: stopped },
    ]
      .map((l) => JSON.stringify(l))
      .join('\n'),
  )
  await sweep(ledger)
  assert.equal(await ended, 'SIGKILL')
  assert.equal(existsSync(spared), false, 'the data of an entry is removed either way')
  assert.equal(existsSync(stopped), false)
  await sweep(join(dir, 'none.jsonl'))
})

test('product.ts imports without the run environment and reads it on first use of p', () => {
  // A child node, so this process's environment and module cache stay as
  // they are.
  const script = [
    "const m = await import('./harness/product.ts')",
    "if (typeof m.helpersFor !== 'function' || typeof m.slidevDeck !== 'function') throw new Error('missing exports')",
    'let failed = ""',
    'try { m.p.appUrl } catch (err) { failed = err.message }',
    'process.stdout.write(failed)',
  ].join('\n')
  const clean = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('E2E_')))
  const bare = spawnSync(process.execPath, ['--input-type=module', '-e', script], { cwd: join(repo, 'test/e2e'), env: clean, encoding: 'utf8' })
  assert.equal(bare.status, 0, bare.stderr)
  assert.match(bare.stdout, /^E2E_TARGET is not set: run the end-to-end tests with make e2e/)
  const env = { ...clean, ...contextEnv(binary) }
  const set = spawnSync(process.execPath, ['--input-type=module', '-e', "const { p } = await import('./harness/product.ts'); process.stdout.write(p.appUrl)"], {
    cwd: join(repo, 'test/e2e'),
    env,
    encoding: 'utf8',
  })
  assert.equal(set.status, 0, set.stderr)
  assert.equal(set.stdout, binary.appUrl)
})
