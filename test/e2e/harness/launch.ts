// Starting the product, for run.ts (the product the suite runs against) and
// for a test that needs a product of its own with other settings, such as
// isolation.test.ts with the decks origin on another host name: the image
// with `docker run`, or bin/slidev-spot on free ports with a new DATA_DIR,
// waiting for /healthz. Each launch appends what it started to a ledger in
// test/e2e/out, which run.ts sweeps at its end, so a test process that was
// stopped half way leaves nothing running.
import { spawn, type ChildProcess, type StdioOptions } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { appendFileSync, closeSync, existsSync, mkdtempSync, openSync, readFileSync, rmSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import type { Site, Target } from './context.ts'

export const repo = resolve(fileURLToPath(new URL('..', import.meta.url)), '../..')
export const image = 'slidev-spot:local'

// E2E_SKIP_BUILD=1: the run uses the image (or bin/slidev-spot) already
// built, as CI does after building the image with buildx and its cache;
// unset or empty: the run builds it. Anything else is a mistake, not a no.
export function skipBuild(env: NodeJS.ProcessEnv): boolean {
  const value = env.E2E_SKIP_BUILD ?? ''
  if (value === '1') return true
  if (value === '') return false
  throw new Error(`E2E_SKIP_BUILD must be 1 or empty, not ${JSON.stringify(value)}`)
}

// The file in test/e2e/out where launch() notes what it started.
export const ledgerFile = 'launched.jsonl'
const healthTimeoutMs = 90_000

export interface Done {
  code: number | null
  signal: NodeJS.Signals | null
  stdout: string
}

// The commands exec is running, which run.ts stops when it is interrupted.
export const children = new Set<ChildProcess>()

// Runs a command to its end. stdout is collected when stdio[1] is 'pipe';
// a command that cannot start ends with code null (spawn reports 'error'
// and then 'close').
export function exec(file: string, args: string[], opts: { cwd?: string; env?: NodeJS.ProcessEnv; stdio?: StdioOptions } = {}): Promise<Done> {
  return new Promise((resolveDone) => {
    const child = spawn(file, args, { cwd: opts.cwd ?? repo, env: opts.env ?? process.env, stdio: opts.stdio ?? ['ignore', 'inherit', 'inherit'] })
    children.add(child)
    let stdout = ''
    child.stdout?.setEncoding('utf8').on('data', (c: string) => (stdout += c))
    child.on('error', (err) => process.stderr.write(`e2e: ${file}: ${err.message}\n`))
    child.on('close', (code, signal) => {
      children.delete(child)
      resolveDone({ code, signal, stdout })
    })
  })
}

export async function must(what: string, file: string, args: string[], opts: Parameters<typeof exec>[2] = {}): Promise<string> {
  const done = await exec(file, args, opts)
  if (done.code !== 0) throw new Error(`${what} failed (${done.signal ?? `exit ${done.code}`}): ${file} ${args.join(' ')}`)
  return done.stdout
}

// Fails at once when docker cannot be used (not installed, or no daemon to
// talk to), naming the way to test without it, rather than letting the
// image build fail with an unclear error.
export async function needDocker(env: NodeJS.ProcessEnv = process.env): Promise<void> {
  const done = await exec('docker', ['info', '--format', '{{.ServerVersion}}'], { env, stdio: ['ignore', 'ignore', 'ignore'] })
  if (done.code === 0) return
  // exec gives a negative code (-errno) when docker could not be started.
  const why = done.code !== null && done.code < 0 ? 'docker is not installed' : `docker info: ${done.signal ?? `exit ${done.code}`}`
  throw new Error(
    `E2E_TARGET=image needs docker, but it is not reachable (${why}): ` +
      'start docker, or run `make e2e E2E_TARGET=binary` to test bin/slidev-spot without it',
  )
}

// The docker bridge network's gateway: where a container reaches a server
// (the test IdP) listening on 0.0.0.0 of a Linux docker host, which the
// browser reaches there too.
export async function dockerGateway(): Promise<string> {
  const out = await must('docker network inspect bridge', 'docker', ['network', 'inspect', 'bridge', '-f', '{{(index .IPAM.Config 0).Gateway}}'], {
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  const gateway = out.trim()
  if (!/^[0-9.]+$/.test(gateway)) throw new Error(`the docker bridge network has no IPv4 gateway (got ${JSON.stringify(gateway)})`)
  return gateway
}

export function freePort(): Promise<number> {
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
// Fails as soon as alive() says the product has stopped, or interrupted()
// says to stop.
export async function waitHealthy(appUrl: string, started: number, alive: () => Promise<boolean>, interrupted: () => boolean = () => false): Promise<number> {
  const deadline = started + healthTimeoutMs
  for (;;) {
    if (interrupted()) throw new Error('interrupted before /healthz answered 200')
    try {
      const res = await fetch(`${appUrl}/healthz`, { signal: AbortSignal.timeout(2_000) })
      await res.body?.cancel()
      if (res.status === 200) return (performance.now() - started) / 1000
    } catch {
      // not accepting connections yet
    }
    const up = await alive()
    if (interrupted()) throw new Error('interrupted before /healthz answered 200')
    if (!up) throw new Error('the product stopped before /healthz answered 200 (see its log)')
    if (performance.now() > deadline) throw new Error(`/healthz did not answer 200 within ${healthTimeoutMs / 1000} s`)
    await new Promise((r) => setTimeout(r, 100))
  }
}

export interface LaunchOptions {
  target: Target
  admin: Site['admin']
  // More environment of the product, such as the OIDC_* settings.
  env?: Record<string, string>
  // Where the product's log goes (with the image: by logs()).
  logFile: string
  // The ledger to note what was started in (see sweep).
  ledger: string
  // The host ports of the app and the decks origin: with the image 3000
  // and 3001 by default, as in the README; with the binary free ones.
  ports?: { app: number; decks: number }
  // The host name of DECKS_URL; localhost (the app's too) by default.
  decksHost?: string
  interrupted?: () => boolean
}

export interface Launched {
  site: Site
  startupSeconds: number
  // Writes the product's log to logFile (with the binary it is already there).
  logs(): Promise<void>
  // Stops the product and removes its data.
  stop(): Promise<void>
}

// One thing launch() started, as a line of the ledger.
export type Started = { container: string; volume: string } | { pid: number; bin: string; dataDir: string }

// Starts the product and waits until it is healthy. When it does not get
// healthy, its log is written and it is stopped before launch fails.
export async function launch(o: LaunchOptions): Promise<Launched> {
  const decksHost = o.decksHost ?? 'localhost'
  const started = o.target === 'image' ? await startImage(o, decksHost) : await startBinary(o, decksHost)
  try {
    const startupSeconds = await waitHealthy(started.site.appUrl, started.began, started.alive, o.interrupted)
    return { site: started.site, startupSeconds, logs: started.logs, stop: started.stop }
  } catch (err) {
    await started.logs().catch(() => undefined)
    await started.stop()
    throw err
  }
}

interface Starting {
  site: Site
  began: number
  alive(): Promise<boolean>
  logs(): Promise<void>
  stop(): Promise<void>
}

function note(ledger: string, s: Started) {
  appendFileSync(ledger, `${JSON.stringify(s)}\n`)
}

const adminEnv = (admin: Site['admin']) => ({ ADMIN_USERNAME: admin.username, ADMIN_PASSWORD: admin.password })

async function startImage(o: LaunchOptions, decksHost: string): Promise<Starting> {
  const id = randomBytes(4).toString('hex')
  const name = `slidev-spot-e2e-${id}`
  const volume = `slidev-spot-e2e-${id}`
  const ports = o.ports ?? { app: 3000, decks: 3001 }
  const appUrl = `http://localhost:${ports.app}`
  const decksUrl = `http://${decksHost}:${ports.decks}`
  const env: Record<string, string> = { ...adminEnv(o.admin), ...o.env }
  // The README's defaults need no setting; other ports or hosts do.
  if (appUrl !== 'http://localhost:3000') env.PUBLIC_URL = appUrl
  if (decksUrl !== 'http://localhost:3001') env.DECKS_URL = decksUrl
  // Noted before anything is made, so a sweep removes what a stopped run
  // made half way.
  note(o.ledger, { container: name, volume })
  const stop = async () => {
    await exec('docker', ['rm', '-f', name], { stdio: ['ignore', 'ignore', 'ignore'] })
    await must('removing the volume', 'docker', ['volume', 'rm', '-f', volume], { stdio: ['ignore', 'ignore', 'inherit'] })
  }
  const logs = async () => {
    const fd = openSync(o.logFile, 'w')
    try {
      await exec('docker', ['logs', name], { stdio: ['ignore', fd, fd] })
    } finally {
      closeSync(fd)
    }
  }
  const began = performance.now()
  try {
    await must('docker volume create', 'docker', ['volume', 'create', volume], { stdio: ['ignore', 'ignore', 'inherit'] })
    await must(
      'docker run',
      'docker',
      [
        'run', '-d', '--name', name,
        '-p', `127.0.0.1:${ports.app}:3000`, '-p', `127.0.0.1:${ports.decks}:3001`,
        '-v', `${volume}:/data`,
        ...Object.keys(env).flatMap((k) => ['-e', k]),
        image,
      ],
      { env: { ...process.env, ...env }, stdio: ['ignore', 'ignore', 'inherit'] },
    )
  } catch (err) {
    await logs().catch(() => undefined)
    await stop().catch(() => undefined)
    throw err
  }
  const alive = async () => (await exec('docker', ['inspect', '-f', '{{.State.Running}}', name], { stdio: ['ignore', 'pipe', 'ignore'] })).stdout.trim() === 'true'
  return { site: { target: 'image', appUrl, decksUrl, admin: o.admin, container: name }, began, alive, logs, stop }
}

async function startBinary(o: LaunchOptions, decksHost: string): Promise<Starting> {
  const bin = join(repo, 'bin', 'slidev-spot')
  const ports = o.ports ?? { app: await freePort(), decks: await freePort() }
  const dataDir = mkdtempSync(join(tmpdir(), 'slidev-spot-e2e-'))
  const appUrl = `http://localhost:${ports.app}`
  const decksUrl = `http://${decksHost}:${ports.decks}`
  const env = {
    ...process.env,
    // SSO only when o.env sets it, never from the caller's environment.
    OIDC_ISSUER: '',
    OIDC_CLIENT_ID: '',
    OIDC_CLIENT_SECRET: '',
    PORT: String(ports.app),
    DECKS_PORT: String(ports.decks),
    DATA_DIR: dataDir,
    PUBLIC_URL: appUrl,
    DECKS_URL: decksUrl,
    ...adminEnv(o.admin),
    ...o.env,
  }
  const fd = openSync(o.logFile, 'w')
  const began = performance.now()
  const child: ChildProcess = spawn(bin, [], { cwd: repo, env, stdio: ['ignore', fd, fd] })
  closeSync(fd)
  let exited = false
  const gone = new Promise<void>((r) => child.on('close', () => ((exited = true), r())))
  child.on('error', (err) => {
    exited = true
    process.stderr.write(`e2e: ${bin}: ${err.message}\n`)
  })
  if (child.pid !== undefined) note(o.ledger, { pid: child.pid, bin, dataDir })
  const stop = async () => {
    if (!exited) {
      child.kill('SIGTERM')
      const timer = setTimeout(() => child.kill('SIGKILL'), 10_000)
      await gone
      clearTimeout(timer)
    }
    rmSync(dataDir, { recursive: true, force: true })
  }
  return {
    site: { target: 'binary', appUrl, decksUrl, admin: o.admin, bin, dataDir },
    began,
    alive: async () => !exited,
    logs: async () => {},
    stop,
  }
}

// The lines of a ledger that parse; a line cut short by a stopped process
// is skipped.
export function parseLedger(text: string): Started[] {
  const out: Started[] = []
  for (const line of text.split('\n')) {
    if (line.trim() === '') continue
    try {
      const v = JSON.parse(line) as Record<string, unknown>
      if (typeof v.container === 'string' && typeof v.volume === 'string') out.push({ container: v.container, volume: v.volume })
      else if (typeof v.pid === 'number' && typeof v.bin === 'string' && typeof v.dataDir === 'string') out.push({ pid: v.pid, bin: v.bin, dataDir: v.dataDir })
    } catch {
      // cut short
    }
  }
  return out
}

// Removes whatever the ledger names that is still there: containers and
// their volumes, and binaries (only a process still running that binary, so
// a reused pid is left alone) and their DATA_DIRs.
export async function sweep(ledger: string): Promise<void> {
  if (!existsSync(ledger)) return
  for (const s of parseLedger(readFileSync(ledger, 'utf8'))) {
    if ('container' in s) {
      await exec('docker', ['rm', '-f', s.container], { stdio: ['ignore', 'ignore', 'ignore'] })
      await exec('docker', ['volume', 'rm', '-f', s.volume], { stdio: ['ignore', 'ignore', 'ignore'] })
      continue
    }
    let cmdline = ''
    try {
      cmdline = readFileSync(`/proc/${s.pid}/cmdline`, 'utf8')
    } catch {
      // gone, or no /proc
    }
    if (cmdline.split('\0')[0] === s.bin) {
      try {
        process.kill(s.pid, 'SIGKILL')
      } catch {
        // gone meanwhile
      }
    }
    rmSync(s.dataDir, { recursive: true, force: true })
  }
}
