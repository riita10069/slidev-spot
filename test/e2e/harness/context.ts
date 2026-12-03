// What harness/run.ts hands to the tests in suite/: the product's URLs, the
// admin it started with, the test IdP, where to write, and a way to make an
// API token. run.ts passes it as E2E_* environment variables (contextEnv);
// the tests read it with product().
import { execFileSync } from 'node:child_process'
import { appendFileSync } from 'node:fs'
import { join } from 'node:path'

export type Target = 'image' | 'binary'

// One running product: its URLs, the admin it started with, and the docker
// container (image mode) or the binary and its DATA_DIR (binary mode) that
// token create runs against.
export interface Site {
  target: Target
  appUrl: string
  decksUrl: string
  admin: { username: string; password: string }
  container?: string
  bin?: string
  dataDir?: string
}

// The product the suite runs against, with the test IdP and where to write.
export interface Context extends Site {
  idp: { issuer: string; clientId: string }
  outDir: string
}

export interface TokenRequest {
  user: string
  name: string
  // An account named like a local and an SSO account needs one of these.
  account?: 'local' | 'sso'
}

const names = {
  target: 'E2E_TARGET',
  appUrl: 'E2E_APP_URL',
  decksUrl: 'E2E_DECKS_URL',
  adminUsername: 'E2E_ADMIN_USERNAME',
  adminPassword: 'E2E_ADMIN_PASSWORD',
  idpIssuer: 'E2E_IDP_ISSUER',
  idpClientId: 'E2E_IDP_CLIENT_ID',
  outDir: 'E2E_OUT_DIR',
  container: 'E2E_CONTAINER',
  bin: 'E2E_BIN',
  dataDir: 'E2E_DATA_DIR',
} as const

export function contextEnv(c: Context): Record<string, string> {
  const env: Record<string, string> = {
    [names.target]: c.target,
    [names.appUrl]: c.appUrl,
    [names.decksUrl]: c.decksUrl,
    [names.adminUsername]: c.admin.username,
    [names.adminPassword]: c.admin.password,
    [names.idpIssuer]: c.idp.issuer,
    [names.idpClientId]: c.idp.clientId,
    [names.outDir]: c.outDir,
  }
  if (c.container !== undefined) env[names.container] = c.container
  if (c.bin !== undefined) env[names.bin] = c.bin
  if (c.dataDir !== undefined) env[names.dataDir] = c.dataDir
  return env
}

export function contextFrom(env: NodeJS.ProcessEnv): Context {
  const need = (name: string) => {
    const v = env[name]
    if (!v) throw new Error(`${name} is not set: run the end-to-end tests with make e2e (harness/run.ts)`)
    return v
  }
  const target = need(names.target)
  if (target !== 'image' && target !== 'binary') throw new Error(`${names.target} must be image or binary, not ${target}`)
  const c: Context = {
    target,
    appUrl: need(names.appUrl),
    decksUrl: need(names.decksUrl),
    admin: { username: need(names.adminUsername), password: need(names.adminPassword) },
    idp: { issuer: need(names.idpIssuer), clientId: need(names.idpClientId) },
    outDir: need(names.outDir),
  }
  if (target === 'image') c.container = need(names.container)
  else {
    c.bin = need(names.bin)
    c.dataDir = need(names.dataDir)
  }
  return c
}

// The command line of `slidev-spot token create` for c: docker exec in the
// container, or the binary with the product's DATA_DIR.
export function tokenCommand(c: Site, req: TokenRequest): { file: string; args: string[]; env?: Record<string, string> } {
  const args = ['token', 'create', '--user', req.user, '--name', req.name]
  if (req.account !== undefined) args.push(`--${req.account}`)
  if (c.target === 'image') return { file: 'docker', args: ['exec', c.container ?? '', '/slidev-spot', ...args] }
  return { file: c.bin ?? '', args, env: { DATA_DIR: c.dataDir ?? '' } }
}

// The file in outDir where record() appends and run.ts reads.
export const recordedFile = 'recorded.jsonl'

// A site that can make API tokens with `slidev-spot token create`.
export interface Running extends Site {
  createToken(req: TokenRequest): string
}

export function running<S extends Site>(s: S): S & Running {
  return {
    ...s,
    createToken(req) {
      const cmd = tokenCommand(s, req)
      const out = execFileSync(cmd.file, cmd.args, {
        encoding: 'utf8',
        env: { ...process.env, ...cmd.env },
        stdio: ['ignore', 'pipe', 'pipe'],
      })
      return out.trim()
    },
  }
}

export interface Product extends Context, Running {
  // Adds a measurement, such as deck_open_seconds, to measurements.json.
  record(name: string, value: number): void
}

let cached: Product | undefined

// The product under test, from the environment run.ts set.
export function product(): Product {
  if (cached !== undefined) return cached
  const c = contextFrom(process.env)
  cached = {
    ...running(c),
    record(name, value) {
      appendFileSync(join(c.outDir, recordedFile), `${JSON.stringify({ name, value })}\n`)
    },
  }
  return cached
}
