// The end-to-end run, started by `make e2e`: builds the product, starts the
// test IdP (harness/idp.ts) and then the product with SSO pointed at it,
// measures, runs `node --test` on each of suite/*.test.ts against it and writes
// measurements.json, summary.md and product.log to test/e2e/out (also
// appending summary.md to $GITHUB_STEP_SUMMARY when set). It never retries,
// always cleans up, and exits non-zero when anything failed.
//
// E2E_TARGET picks how the product runs:
//   image (default)  `docker build -t slidev-spot:local .`, then `docker run`
//                    as the README does, on ports 3000 and 3001 with a fresh
//                    volume; the IdP listens on 0.0.0.0 and its issuer is the
//                    docker bridge gateway, which the browser and the
//                    container both reach on a Linux docker host (not with
//                    Docker Desktop, whose gateway is inside its VM).
//   binary           `make build`, then bin/slidev-spot on free ports with a
//                    fresh DATA_DIR; everything on 127.0.0.1.
import { spawn, type ChildProcess, type StdioOptions } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { appendFileSync, closeSync, existsSync, globSync, mkdirSync, mkdtempSync, openSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { basename, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { contextEnv, recordedFile, type Context, type Target } from './context.ts'
import { startIdp, type Idp } from './idp.ts'
import type { Result } from './reporter.ts'
import { parseImageSize, parseRecorded, parseResults, passed, summaryMarkdown, tally, type ImageSize, type Measurements } from './report.ts'

const e2eDir = fileURLToPath(new URL('..', import.meta.url))
const repo = resolve(e2eDir, '../..')
const outDir = join(e2eDir, 'out')
const image = 'slidev-spot:local'
const healthTimeoutMs = 90_000

const log = (line: string) => process.stderr.write(`e2e: ${line}\n`)

interface Done {
  code: number | null
  signal: NodeJS.Signals | null
  stdout: string
}

// The commands exec is running, stopped when run.ts is interrupted.
const children = new Set<ChildProcess>()

// Runs a command to its end. stdout is collected when stdio[1] is 'pipe';
// a command that cannot start ends with code null (spawn reports 'error'
// and then 'close').
function exec(file: string, args: string[], opts: { cwd?: string; env?: NodeJS.ProcessEnv; stdio?: StdioOptions } = {}): Promise<Done> {
  return new Promise((resolveDone) => {
    const child = spawn(file, args, { cwd: opts.cwd ?? repo, env: opts.env ?? process.env, stdio: opts.stdio ?? ['ignore', 'inherit', 'inherit'] })
    children.add(child)
    let stdout = ''
    child.stdout?.setEncoding('utf8').on('data', (c: string) => (stdout += c))
    child.on('error', (err) => log(`${file}: ${err.message}`))
    child.on('close', (code, signal) => {
      children.delete(child)
      resolveDone({ code, signal, stdout })
    })
  })
}

async function must(what: string, file: string, args: string[], opts: Parameters<typeof exec>[2] = {}): Promise<string> {
  const done = await exec(file, args, opts)
  if (done.code !== 0) throw new Error(`${what} failed (${done.signal ?? `exit ${done.code}`}): ${file} ${args.join(' ')}`)
  return done.stdout
}

function freePort(): Promise<number> {
  return new Promise((resolvePort, reject) => {
    const s = createServer()
    s.once('error', reject)
    s.listen(0, '127.0.0.1', () => {
      const { port } = s.address() as { port: number }
      s.close(() => resolvePort(port))
    })
  })
}

// Polls /healthz until it answers 200 and returns the seconds since started.
// Fails as soon as alive() says the product has stopped.
async function waitHealthy(run: Run, appUrl: string, started: number, alive: () => Promise<boolean>): Promise<number> {
  const deadline = started + healthTimeoutMs
  for (;;) {
    if (run.interrupted) throw new Error('interrupted before /healthz answered 200')
    try {
      const res = await fetch(`${appUrl}/healthz`, { signal: AbortSignal.timeout(2_000) })
      await res.body?.cancel()
      if (res.status === 200) return (performance.now() - started) / 1000
    } catch {
      // not accepting connections yet
    }
    const up = await alive()
    if (run.interrupted) throw new Error('interrupted before /healthz answered 200')
    if (!up) throw new Error('the product stopped before /healthz answered 200 (see product.log)')
    if (performance.now() > deadline) throw new Error(`/healthz did not answer 200 within ${healthTimeoutMs / 1000} s`)
    await new Promise((r) => setTimeout(r, 100))
  }
}

interface Running {
  context: Context
  startupSeconds: number
}

type Cleanup = () => Promise<void> | void

class Run {
  readonly cleanups: Cleanup[] = []
  readonly errors: string[] = []
  // Set by SIGINT or SIGTERM: the run stops at its next step and cleans up.
  interrupted = false
  // Writes the product's log to product.log; set as soon as the product was
  // launched, so a product that never gets healthy leaves its log too.
  collectLogs: () => Promise<void> = async () => {}

  defer(fn: Cleanup) {
    this.cleanups.push(fn)
  }

  async cleanup() {
    while (this.cleanups.length > 0) {
      const fn = this.cleanups.pop()
      try {
        await fn?.()
      } catch (err) {
        this.errors.push(`cleanup: ${(err as Error).message}`)
      }
    }
  }
}

function idpEnv(idp: Idp, admin: Context['admin']): Record<string, string> {
  return {
    ADMIN_USERNAME: admin.username,
    ADMIN_PASSWORD: admin.password,
    OIDC_ISSUER: idp.issuer,
    OIDC_CLIENT_ID: idp.clientId,
    OIDC_CLIENT_SECRET: idp.clientSecret,
  }
}

async function startImage(run: Run, idp: Idp, admin: Context['admin']): Promise<Running> {
  const id = randomBytes(4).toString('hex')
  const name = `slidev-spot-e2e-${id}`
  const volume = `slidev-spot-e2e-${id}`
  await must('docker volume create', 'docker', ['volume', 'create', volume], { stdio: ['ignore', 'ignore', 'inherit'] })
  run.defer(() => must('removing the volume', 'docker', ['volume', 'rm', '-f', volume], { stdio: ['ignore', 'ignore', 'inherit'] }).then(() => undefined))
  // Registered before docker run, so a run stopped half way removes it too.
  run.defer(async () => {
    await exec('docker', ['rm', '-f', name], { stdio: ['ignore', 'ignore', 'ignore'] })
  })
  const env = { ...process.env, ...idpEnv(idp, admin) }
  const started = performance.now()
  await must('docker run', 'docker', [
    'run', '-d', '--name', name,
    '-p', '3000:3000', '-p', '3001:3001',
    '-v', `${volume}:/data`,
    '-e', 'ADMIN_USERNAME', '-e', 'ADMIN_PASSWORD',
    '-e', 'OIDC_ISSUER', '-e', 'OIDC_CLIENT_ID', '-e', 'OIDC_CLIENT_SECRET',
    image,
  ], { env, stdio: ['ignore', 'ignore', 'inherit'] })
  const logFile = join(outDir, 'product.log')
  run.collectLogs = async () => {
    const fd = openSync(logFile, 'w')
    try {
      await exec('docker', ['logs', name], { stdio: ['ignore', fd, fd] })
    } finally {
      closeSync(fd)
    }
  }
  const appUrl = 'http://localhost:3000'
  const alive = async () => (await exec('docker', ['inspect', '-f', '{{.State.Running}}', name], { stdio: ['ignore', 'pipe', 'ignore'] })).stdout.trim() === 'true'
  const startupSeconds = await waitHealthy(run, appUrl, started, alive)
  return {
    context: { target: 'image', appUrl, decksUrl: 'http://localhost:3001', admin, idp: { issuer: idp.issuer, clientId: idp.clientId }, outDir, container: name },
    startupSeconds,
  }
}

async function startBinary(run: Run, idp: Idp, admin: Context['admin']): Promise<Running> {
  const bin = join(repo, 'bin', 'slidev-spot')
  const [port, decksPort] = [await freePort(), await freePort()]
  const dataDir = mkdtempSync(join(tmpdir(), 'slidev-spot-e2e-'))
  run.defer(() => rmSync(dataDir, { recursive: true, force: true }))
  const appUrl = `http://localhost:${port}`
  const decksUrl = `http://localhost:${decksPort}`
  const env = {
    ...process.env,
    PORT: String(port),
    DECKS_PORT: String(decksPort),
    DATA_DIR: dataDir,
    PUBLIC_URL: appUrl,
    DECKS_URL: decksUrl,
    ...idpEnv(idp, admin),
  }
  const fd = openSync(join(outDir, 'product.log'), 'w')
  const started = performance.now()
  const child: ChildProcess = spawn(bin, [], { cwd: repo, env, stdio: ['ignore', fd, fd] })
  closeSync(fd)
  let exited = false
  const gone = new Promise<void>((r) => child.on('close', () => ((exited = true), r())))
  child.on('error', (err) => {
    exited = true
    log(`${bin}: ${err.message}`)
  })
  run.defer(async () => {
    if (exited) return
    child.kill('SIGTERM')
    const timer = setTimeout(() => child.kill('SIGKILL'), 10_000)
    await gone
    clearTimeout(timer)
  })
  const startupSeconds = await waitHealthy(run, appUrl, started, async () => !exited)
  return {
    context: { target: 'binary', appUrl, decksUrl, admin, idp: { issuer: idp.issuer, clientId: idp.clientId }, outDir, bin, dataDir },
    startupSeconds,
  }
}

async function build(target: Target): Promise<ImageSize | null> {
  if (target === 'image') {
    log(`docker build -t ${image} .`)
    await must('docker build', 'docker', ['build', '-t', image, '.'])
    const line = await must('make -s image-size', 'make', ['-s', 'image-size'], { stdio: ['ignore', 'pipe', 'inherit'] })
    const size = parseImageSize(line)
    if (size === null) throw new Error(`make -s image-size printed ${JSON.stringify(line.trim())}, not "<N>MB image|contents"`)
    return size
  }
  log('make build')
  await must('make build', 'make', ['build'], { stdio: ['ignore', process.stderr, 'inherit'] })
  // What make image-size prints without docker: the binary, in 10^6 bytes.
  return { mb: Number((statSync(join(repo, 'bin', 'slidev-spot')).size / 1e6).toFixed(1)), of: 'contents' }
}

async function dockerGateway(): Promise<string> {
  const out = await must('docker network inspect bridge', 'docker', ['network', 'inspect', 'bridge', '-f', '{{(index .IPAM.Config 0).Gateway}}'], {
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  const gateway = out.trim()
  if (!/^[0-9.]+$/.test(gateway)) throw new Error(`the docker bridge network has no IPv4 gateway (got ${JSON.stringify(gateway)})`)
  return gateway
}

// Runs each suite file in its own `node --test`, one after another, so a
// result names the file it came from even when a helper (browserTest)
// declared the test, and returns the results and the files whose run failed
// without a failed test (node reports why on stderr).
async function runSuite(run: Run, context: Context): Promise<{ results: Result[]; broken: string[] }> {
  const files = globSync('suite/*.test.ts', { cwd: e2eDir }).sort()
  const dir = join(outDir, 'results')
  mkdirSync(dir, { recursive: true })
  const results: Result[] = []
  const broken: string[] = []
  for (const file of files) {
    if (run.interrupted) break
    const out = join(dir, `${basename(file, '.test.ts')}.jsonl`)
    const done = await exec(
      process.execPath,
      [
        '--test',
        '--test-reporter=spec',
        '--test-reporter-destination=stdout',
        '--test-reporter=./harness/reporter.ts',
        `--test-reporter-destination=${out}`,
        file,
      ],
      { cwd: e2eDir, env: { ...process.env, ...contextEnv(context) }, stdio: ['ignore', 'inherit', 'inherit'] },
    )
    const got = existsSync(out) ? parseResults(readFileSync(out, 'utf8')).map((r) => ({ ...r, file })) : []
    results.push(...got)
    if (done.code !== 0 && !got.some((r) => r.status === 'fail')) broken.push(`${file}: node --test ended with ${done.signal ?? `exit ${done.code}`}`)
  }
  return { results, broken }
}

async function main(): Promise<number> {
  const startedAt = new Date()
  const began = performance.now()
  const target = (process.env.E2E_TARGET || 'image') as Target
  if (target !== 'image' && target !== 'binary') {
    log(`E2E_TARGET must be image or binary, not ${JSON.stringify(target)}`)
    return 2
  }
  rmSync(outDir, { recursive: true, force: true })
  mkdirSync(outDir, { recursive: true })

  const run = new Run()
  const m: Measurements = {
    target,
    started_at: startedAt.toISOString(),
    startup_seconds: null,
    deck_open_seconds: null,
    image_size: null,
    tests: { passed: 0, failed: 0, skipped: 0 },
    duration_seconds: 0,
    failures: [],
    errors: run.errors,
  }
  // The first signal stops the commands running now (the build, a suite
  // file) and lets the run clean up and report; a second one exits at once.
  const onSignal = (signal: NodeJS.Signals) => {
    if (run.interrupted) process.exit(1)
    run.interrupted = true
    log(`${signal}: stopping and cleaning up`)
    run.errors.push(`interrupted by ${signal}`)
    for (const child of children) child.kill('SIGTERM')
  }
  process.on('SIGINT', onSignal)
  process.on('SIGTERM', onSignal)

  try {
    m.image_size = await build(target)
    if (run.interrupted) throw new Error('interrupted after the build')
    const admin = { username: 'admin', password: `e2e-${randomBytes(12).toString('base64url')}` }
    const idp =
      target === 'image'
        ? await startIdp({ listen: '0.0.0.0', host: await dockerGateway() })
        : await startIdp({ listen: '127.0.0.1', host: '127.0.0.1' })
    run.defer(() => idp.close())
    log(`test IdP at ${idp.issuer}`)
    const running = await (target === 'image' ? startImage(run, idp, admin) : startBinary(run, idp, admin))
    m.startup_seconds = Number(running.startupSeconds.toFixed(3))
    log(`product at ${running.context.appUrl} (decks ${running.context.decksUrl}), healthy after ${m.startup_seconds} s`)

    const { results, broken } = await runSuite(run, running.context)
    m.tests = tally(results)
    m.failures = results.filter((r) => r.status === 'fail').map((r) => ({ name: r.name, file: r.file, error: r.error ?? '' }))
    run.errors.push(...broken)
    if (m.tests.passed + m.tests.failed === 0) run.errors.push('no test ran')
    const recorded = join(outDir, recordedFile)
    if (existsSync(recorded)) {
      const seconds = parseRecorded(readFileSync(recorded, 'utf8')).deck_open_seconds
      if (seconds !== undefined) m.deck_open_seconds = Number(seconds.toFixed(3))
    }
  } catch (err) {
    run.errors.push((err as Error).message)
  } finally {
    await run.collectLogs().catch((err: Error) => run.errors.push(`docker logs: ${err.message}`))
    await run.cleanup()
  }
  m.duration_seconds = Number(((performance.now() - began) / 1000).toFixed(1))
  writeFileSync(join(outDir, 'measurements.json'), `${JSON.stringify(m, null, 2)}\n`)
  const summary = summaryMarkdown(m)
  writeFileSync(join(outDir, 'summary.md'), summary)
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary)
  process.stderr.write(`\n${summary}`)
  log(`wrote ${relative(repo, outDir)}/{measurements.json,summary.md,product.log}`)
  return passed(m) ? 0 : 1
}

process.exitCode = await main()
