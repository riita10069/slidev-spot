// The end-to-end run, started by `make e2e`: builds the product, starts the
// test IdP (harness/idp.ts) and then the product (harness/launch.ts) with SSO
// pointed at it, measures, runs `node --test` on each of suite/*.test.ts
// against it and writes measurements.json, summary.md and product.log to
// test/e2e/out (also appending summary.md to $GITHUB_STEP_SUMMARY when set).
// It never retries, always cleans up (also what a test file launched, from
// the ledger), and exits non-zero when anything failed.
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
// E2E_SKIP_BUILD=1 skips the build and uses the slidev-spot:local image or
// the bin/slidev-spot already there (CI builds the image beforehand).
import { randomBytes } from 'node:crypto'
import { appendFileSync, existsSync, globSync, mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { basename, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

import { contextEnv, recordedFile, type Context, type Target } from './context.ts'
import { startIdp, type Idp } from './idp.ts'
import { children, exec, image, launch, ledgerFile, must, needDocker, repo, skipBuild, sweep } from './launch.ts'
import type { Result } from './reporter.ts'
import { parseImageSize, parseRecorded, parseResults, passed, summaryMarkdown, tally, type ImageSize, type Measurements } from './report.ts'

const e2eDir = fileURLToPath(new URL('..', import.meta.url))
const outDir = join(e2eDir, 'out')

const log = (line: string) => process.stderr.write(`e2e: ${line}\n`)

type Cleanup = () => Promise<void> | void

class Run {
  readonly cleanups: Cleanup[] = []
  readonly errors: string[] = []
  // Set by SIGINT or SIGTERM: the run stops at its next step and cleans up.
  interrupted = false
  // Writes the product's log to product.log; set once the product is
  // healthy (launch writes the log itself when it never gets there).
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

function idpEnv(idp: Idp): Record<string, string> {
  return {
    OIDC_ISSUER: idp.issuer,
    OIDC_CLIENT_ID: idp.clientId,
    OIDC_CLIENT_SECRET: idp.clientSecret,
  }
}

async function build(target: Target, skip: boolean): Promise<ImageSize | null> {
  if (target === 'image') {
    await needDocker()
    if (skip) {
      log(`E2E_SKIP_BUILD=1: using the image ${image} as it is`)
      const found = await exec('docker', ['image', 'inspect', image], { stdio: ['ignore', 'ignore', 'ignore'] })
      if (found.code !== 0) throw new Error(`E2E_SKIP_BUILD=1, but there is no image ${image}: build it first (docker build -t ${image} .)`)
    } else {
      log(`docker build -t ${image} .`)
      await must('docker build', 'docker', ['build', '-t', image, '.'])
    }
    // With E2E_SKIP_BUILD=1 in the environment, make image-size measures
    // the image without building it either.
    const line = await must('make -s image-size', 'make', ['-s', 'image-size'], { stdio: ['ignore', 'pipe', 'inherit'] })
    const size = parseImageSize(line)
    if (size === null) throw new Error(`make -s image-size printed ${JSON.stringify(line.trim())}, not "<N>MB image|contents"`)
    return size
  }
  const bin = join(repo, 'bin', 'slidev-spot')
  if (skip) {
    log('E2E_SKIP_BUILD=1: using bin/slidev-spot as it is')
    if (!existsSync(bin)) throw new Error('E2E_SKIP_BUILD=1, but there is no bin/slidev-spot: build it first (make build)')
  } else {
    log('make build')
    await must('make build', 'make', ['build'], { stdio: ['ignore', process.stderr, 'inherit'] })
  }
  // What make image-size prints without docker: the binary, in 10^6 bytes.
  return { mb: Number((statSync(bin).size / 1e6).toFixed(1)), of: 'contents' }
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
  let skip: boolean
  try {
    skip = skipBuild(process.env)
  } catch (err) {
    log((err as Error).message)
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

  // Swept last: whatever a test process launched and left running.
  const ledger = join(outDir, ledgerFile)
  run.defer(() => sweep(ledger))
  try {
    m.image_size = await build(target, skip)
    if (run.interrupted) throw new Error('interrupted after the build')
    const admin = { username: 'admin', password: `e2e-${randomBytes(12).toString('base64url')}` }
    const idp =
      target === 'image'
        ? await startIdp({ listen: '0.0.0.0', host: await dockerGateway() })
        : await startIdp({ listen: '127.0.0.1', host: '127.0.0.1' })
    run.defer(() => idp.close())
    log(`test IdP at ${idp.issuer}`)
    const launched = await launch({
      target,
      admin,
      env: idpEnv(idp),
      logFile: join(outDir, 'product.log'),
      ledger,
      interrupted: () => run.interrupted,
    })
    run.collectLogs = launched.logs
    run.defer(() => launched.stop())
    m.startup_seconds = Number(launched.startupSeconds.toFixed(3))
    log(`product at ${launched.site.appUrl} (decks ${launched.site.decksUrl}), healthy after ${m.startup_seconds} s`)
    const context: Context = { ...launched.site, idp: { issuer: idp.issuer, clientId: idp.clientId }, outDir }

    const { results, broken } = await runSuite(run, context)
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
