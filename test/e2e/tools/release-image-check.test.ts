import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { chmodSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { type TestContext, test } from 'node:test'

const script = join(import.meta.dirname, 'release-image-check.sh')
const repo = join(import.meta.dirname, '..', '..', '..')
const image = 'slidev-spot:check-test'

// What a fake docker, curl or smoke command does, set per run in its
// environment: FAKE_INFO, FAKE_IMAGE and FAKE_RUN are exit statuses, FAKE_RUNNING
// what docker inspect says of the container, FAKE_CREATED 0 when docker run
// made no container or volume, FAKE_CURL and FAKE_SMOKE exit statuses.
interface Fakes {
  info?: number
  image?: number
  run?: number
  running?: 'true' | 'false'
  created?: 0 | 1
  curl?: number
  smoke?: number
}

interface Run {
  status: number | null
  stdout: string
  stderr: string
  // Every call of a fake, its name first, then its arguments one by one.
  calls: string[][]
  // ADMIN_PASSWORD as docker run and the smoke command saw it in their environment.
  dockerPassword: string
  smokePassword: string
  smokeUser: string
}

// Fakes on PATH that note each call (arguments separated by \x1f, one call a
// line) and, for docker run and the smoke command, the environment they got.
function fakes(t: TestContext): string {
  const dir = mkdtempSync(join(tmpdir(), 'image-check-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const note = (who: string) => `printf '%s\\037' ${who} "$@" >> '${dir}/calls'; echo >> '${dir}/calls'`
  const write = (file: string, lines: string[]) => {
    writeFileSync(join(dir, file), ['#!/bin/sh', ...lines, ''].join('\n'))
    chmodSync(join(dir, file), 0o755)
  }
  write('docker', [
    note('docker'),
    // What does not exist answers as docker does.
    '[ "${FAKE_CREATED:-1}" = 1 ] || case "$1" in inspect|logs|rm) echo "Error: No such container: $2" >&2; exit 1 ;; volume) echo "Error: No such volume: $3" >&2; exit 1 ;; esac',
    // FAKE_DAEMON_LOST=<error>: the daemon is gone after docker run; FAKE_RM=container
    // or volume: that removal fails while inspect still finds it.
    '[ -z "${FAKE_DAEMON_LOST:-}" ] || case "$1" in inspect|logs|rm|volume) echo "$FAKE_DAEMON_LOST" >&2; exit 1 ;; esac',
    '[ "${FAKE_RM:-}" != container ] || [ "$1" != rm ] || { echo "Error: could not remove $3" >&2; exit 1; }',
    '[ "${FAKE_RM:-}" != volume ] || [ "$1 $2" != "volume rm" ] || { echo "Error: volume is in use" >&2; exit 1; }',
    'case "$1" in',
    '  info) exit "${FAKE_INFO:-0}" ;;',
    '  image) [ "${FAKE_IMAGE:-0}" = 0 ] || { echo "Error: No such image: $3" >&2; exit 1; }; echo "[]"; exit 0 ;;',
    `  run) printf '%s' "$ADMIN_PASSWORD" > '${dir}/docker-password'; [ "\${FAKE_RUN:-0}" = 0 ] || { echo "docker: port is already allocated" >&2; exit 125; }; echo 0123abcd; exit 0 ;;`,
    '  build) exit 0 ;;',
    '  inspect) echo "${FAKE_RUNNING:-true}"; exit 0 ;;',
    '  logs) echo "server log line"; exit 0 ;;',
    '  rm|volume) echo "$3"; exit 0 ;;',
    'esac',
    'echo "unexpected docker $*" >&2; exit 1',
  ])
  write('curl', [note('curl'), 'exit "${FAKE_CURL:-0}"'])
  write('smoke', [
    note('smoke'),
    `printf '%s' "$ADMIN_PASSWORD" > '${dir}/smoke-password'`,
    `printf '%s' "$ADMIN_USERNAME" > '${dir}/smoke-user'`,
    'echo "smoke: ok all"',
    'exit "${FAKE_SMOKE:-0}"',
  ])
  return dir
}

function check(t: TestContext, f: Fakes = {}, extra: NodeJS.ProcessEnv = {}, command: string[] = ['sh', script, image]): Run {
  const dir = fakes(t)
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    PATH: `${dir}:${process.env.PATH}`,
    CHECK_SMOKE: join(dir, 'smoke'),
    CHECK_HEALTH_TIMEOUT: '0',
    FAKE_INFO: String(f.info ?? 0),
    FAKE_IMAGE: String(f.image ?? 0),
    FAKE_RUN: String(f.run ?? 0),
    FAKE_RUNNING: f.running ?? 'true',
    FAKE_CREATED: String(f.created ?? 1),
    FAKE_CURL: String(f.curl ?? 0),
    FAKE_SMOKE: String(f.smoke ?? 0),
    ...extra,
  }
  // CI runs these tests on GitHub Actions: masking is tested on its own.
  if (!('GITHUB_ACTIONS' in extra)) delete env.GITHUB_ACTIONS
  for (const k of ['ADMIN_USERNAME', 'ADMIN_PASSWORD', 'CHECK_APP_PORT', 'CHECK_DECKS_PORT', 'E2E_SKIP_BUILD', 'MAKEFLAGS']) if (!(k in extra)) delete env[k]
  const done = spawnSync(command[0] ?? 'sh', command.slice(1), { cwd: repo, env, encoding: 'utf8', timeout: 20_000 })
  const read = (file: string) => (existsSync(join(dir, file)) ? readFileSync(join(dir, file), 'utf8') : '')
  return {
    status: done.status,
    stdout: done.stdout,
    stderr: done.stderr,
    calls: read('calls')
      .split('\n')
      .filter((l) => l !== '')
      .map((l) => l.split('\x1f').slice(0, -1)),
    dockerPassword: read('docker-password'),
    smokePassword: read('smoke-password'),
    smokeUser: read('smoke-user'),
  }
}

const dockerRun = (r: Run) => r.calls.find((c) => c[0] === 'docker' && c[1] === 'run')
const valueOf = (args: string[], flag: string) => args.filter((_, i) => args[i - 1] === flag)
const one = (args: string[], flag: string): string => {
  const values = valueOf(args, flag)
  assert.equal(values.length, 1, `one ${flag}`)
  return values[0] ?? ''
}
const reasons = (r: Run) => r.stderr.split('\n').filter((l) => l.startsWith('release-image-check: '))

// The container and the volume of a run, from its docker run.
function removed(r: Run): { container: boolean; volume: boolean } {
  const run = dockerRun(r)
  assert.ok(run, 'docker run was called')
  const name = one(run, '--name')
  const volume = one(run, '-v').replace(/:\/data$/, '')
  const has = (...args: string[]) => r.calls.some((c) => c.join(' ') === ['docker', ...args].join(' '))
  return { container: has('rm', '-f', name), volume: has('volume', 'rm', '-f', volume) }
}

test('a passing run boots the image on loopback with the Quick start values and runs the smoke check', (t) => {
  const r = check(t)
  assert.equal(r.status, 0, r.stderr)
  assert.equal(r.stdout, `smoke: ok all\nrelease-image-check: ${image} booted and passed the smoke check\n`)
  assert.equal(r.stderr, '')
  const run = dockerRun(r)
  assert.ok(run)
  assert.equal(run.at(-1), image)
  const ports = valueOf(run, '-p')
  assert.deepEqual(ports, ['127.0.0.1:3000:3000', '127.0.0.1:3001:3001'])
  // Nothing binds all interfaces or a bare port.
  for (const p of ports) assert.match(p, /^127\.0\.0\.1:\d+:\d+$/)
  assert.ok(!run.some((a) => a.includes('0.0.0.0')))
  // -e names each value only; the values are docker run's environment.
  assert.deepEqual(valueOf(run, '-e'), ['PUBLIC_URL', 'DECKS_URL', 'ADMIN_USERNAME', 'ADMIN_PASSWORD'])
  const name = one(run, '--name')
  assert.match(name, /^slidev-spot-check-\d+-[0-9a-f]{8}$/)
  assert.deepEqual(valueOf(run, '-v'), [`${name}:/data`])
  assert.ok(r.calls.some((c) => c.join(' ') === 'curl -sf -m 2 -o /dev/null http://localhost:3000/healthz'))
  assert.deepEqual(r.calls.find((c) => c[0] === 'smoke'), ['smoke', 'http://localhost:3000', 'http://localhost:3001'])
  assert.equal(r.smokeUser, 'admin')
  assert.deepEqual(removed(r), { container: true, volume: true })
  // No container log after a passing run.
  assert.ok(!r.calls.some((c) => c[1] === 'logs'))
})

test('CHECK_APP_PORT and CHECK_DECKS_PORT move the loopback ports and the URLs with them', (t) => {
  const r = check(t, {}, { CHECK_APP_PORT: '4300', CHECK_DECKS_PORT: '4301' })
  assert.equal(r.status, 0, r.stderr)
  const run = dockerRun(r)
  assert.ok(run)
  assert.deepEqual(valueOf(run, '-p'), ['127.0.0.1:4300:3000', '127.0.0.1:4301:3001'])
  assert.deepEqual(r.calls.find((c) => c[0] === 'smoke'), ['smoke', 'http://localhost:4300', 'http://localhost:4301'])
})

test('the generated password reaches docker run and the smoke check by environment only, and is never printed', (t) => {
  const a = check(t)
  const b = check(t)
  for (const r of [a, b]) {
    assert.equal(r.status, 0, r.stderr)
    assert.match(r.dockerPassword, /^[A-Za-z0-9_-]{24,}$/)
    assert.equal(r.smokePassword, r.dockerPassword)
    for (const c of r.calls) for (const arg of c) assert.ok(!arg.includes(r.dockerPassword), `${c[0]} got the password as an argument`)
    assert.ok(!r.stdout.includes(r.dockerPassword))
    assert.ok(!r.stderr.includes(r.dockerPassword))
  }
  assert.notEqual(a.dockerPassword, b.dockerPassword)
  assert.notEqual(one(dockerRun(a) ?? [], '--name'), one(dockerRun(b) ?? [], '--name'))
})

test('on GitHub Actions the password is masked first, and printed nowhere else', (t) => {
  const r = check(t, {}, { GITHUB_ACTIONS: 'true' })
  assert.equal(r.status, 0, r.stderr)
  const lines = r.stdout.split('\n')
  assert.equal(lines[0], `::add-mask::${r.dockerPassword}`)
  assert.equal(r.stdout.split(r.dockerPassword).length, 2)
  assert.ok(!r.stderr.includes(r.dockerPassword))
})

test('a failed smoke check keeps its status, prints the container log and still removes the container and the volume', (t) => {
  const r = check(t, { smoke: 3 })
  assert.equal(r.status, 3)
  assert.deepEqual(reasons(r), [`release-image-check: the smoke check of ${image} failed (exit 3)`])
  assert.match(r.stderr, /== docker logs slidev-spot-check-\d+-[0-9a-f]{8}\nserver log line\n/)
  assert.ok(!r.stdout.includes('passed the smoke check'))
  assert.deepEqual(removed(r), { container: true, volume: true })
})

test('a failed docker run fails with one line and still removes the container and the volume', (t) => {
  const r = check(t, { run: 1 })
  assert.equal(r.status, 1)
  assert.deepEqual(reasons(r), [`release-image-check: docker run ${image} failed`])
  assert.deepEqual(removed(r), { container: true, volume: true })
  assert.ok(!r.calls.some((c) => c[0] === 'curl' || c[0] === 'smoke'))
})

test('a docker run that made no container fails with that one line only, and still tries both removals', (t) => {
  const r = check(t, { run: 1, created: 0 })
  assert.equal(r.status, 1)
  assert.equal(r.stderr, `docker: port is already allocated\nrelease-image-check: docker run ${image} failed\n`)
  assert.deepEqual(removed(r), { container: true, volume: true })
  assert.ok(!r.calls.some((c) => c[1] === 'logs'))
})

test('a removal that leaves the container or the volume behind adds its line and keeps the status', (t) => {
  const container = check(t, {}, { FAKE_RM: 'container' })
  assert.equal(container.status, 0)
  const name = one(dockerRun(container) ?? [], '--name')
  assert.deepEqual(reasons(container), [`release-image-check: docker rm -f ${name} failed`])

  const volume = check(t, { smoke: 1 }, { FAKE_RM: 'volume' })
  assert.equal(volume.status, 1)
  const v = one(dockerRun(volume) ?? [], '-v').replace(/:\/data$/, '')
  assert.deepEqual(reasons(volume), [
    `release-image-check: the smoke check of ${image} failed (exit 1)`,
    `release-image-check: docker volume rm -f ${v} failed`,
  ])
})

test('when docker is lost before the clean-up, both removals are reported as failed', (t) => {
  const lost = ['Cannot connect to the Docker daemon at unix:///var/run/docker.sock', 'error during connect: dial tcp: lookup daemon.invalid: no such host']
  for (const error of lost) {
    const r = check(t, { smoke: 1 }, { FAKE_DAEMON_LOST: error })
    assert.equal(r.status, 1)
    const name = one(dockerRun(r) ?? [], '--name')
    assert.deepEqual(reasons(r), [
      `release-image-check: the smoke check of ${image} failed (exit 1)`,
      `release-image-check: docker rm -f ${name} failed`,
      `release-image-check: docker volume rm -f ${name} failed`,
    ], error)
  }
})

test('a container that exits fails at once with one line, without the smoke check', (t) => {
  const r = check(t, { curl: 7, running: 'false' }, { CHECK_HEALTH_TIMEOUT: '90' })
  assert.equal(r.status, 1)
  assert.deepEqual(reasons(r), ['release-image-check: the container exited before http://localhost:3000/healthz answered'])
  assert.equal(r.calls.filter((c) => c[0] === 'curl').length, 1)
  assert.ok(!r.calls.some((c) => c[0] === 'smoke'))
  assert.deepEqual(removed(r), { container: true, volume: true })
})

test('a /healthz that does not answer in time fails with one line', (t) => {
  const r = check(t, { curl: 7 })
  assert.equal(r.status, 1)
  assert.deepEqual(reasons(r), ['release-image-check: http://localhost:3000/healthz did not answer within 0 s'])
  assert.ok(!r.calls.some((c) => c[0] === 'smoke'))
  assert.deepEqual(removed(r), { container: true, volume: true })
})

test('a missing image fails with one line before anything runs', (t) => {
  const r = check(t, { image: 1 })
  assert.equal(r.status, 1)
  assert.equal(r.stderr, `release-image-check: docker image inspect ${image} failed: build or pull the image first\n`)
  assert.equal(r.stdout, '')
  assert.ok(!r.calls.some((c) => c[0] === 'docker' && ['run', 'rm', 'volume'].includes(c[1] ?? '')))
})

test('an unreachable docker fails with one line', (t) => {
  const r = check(t, { info: 1 })
  assert.equal(r.status, 1)
  assert.equal(r.stderr, `release-image-check: docker is not reachable (docker info failed), so ${image} cannot be checked here\n`)
  assert.deepEqual(r.calls, [['docker', 'info']])
})

test('without an image it prints its usage', () => {
  const done = spawnSync('sh', [script], { encoding: 'utf8' })
  assert.equal(done.status, 2)
  assert.equal(done.stderr, 'release-image-check: usage: sh test/e2e/tools/release-image-check.sh <image>\n')
})

test('make image-check builds slidev-spot:local and checks it, or with E2E_SKIP_BUILD=1 checks the one already built', (t) => {
  const make = ['make', '-s', 'image-check']
  const built = check(t, {}, {}, make)
  assert.equal(built.status, 0, built.stderr)
  assert.deepEqual(built.calls.slice(0, 2), [['docker', 'info'], ['docker', 'build', '-t', 'slidev-spot:local', '.']])
  assert.equal(dockerRun(built)?.at(-1), 'slidev-spot:local')
  assert.match(built.stdout, /release-image-check: slidev-spot:local booted and passed the smoke check\n$/)

  const skipped = check(t, {}, { E2E_SKIP_BUILD: '1' }, make)
  assert.equal(skipped.status, 0, skipped.stderr)
  assert.ok(!skipped.calls.some((c) => c[1] === 'build'))
  assert.equal(dockerRun(skipped)?.at(-1), 'slidev-spot:local')
})

test('make image-check stops with one line, before building, when docker is not reachable', (t) => {
  const r = check(t, { info: 1 }, {}, ['make', '-s', 'image-check'])
  assert.notEqual(r.status, 0)
  assert.deepEqual(r.calls, [['docker', 'info']])
  assert.equal(r.stderr.split('\n')[0], 'image-check: docker is not reachable (docker info failed), so slidev-spot:local cannot be built or checked here')
  assert.doesNotMatch(r.stderr, /release-image-check:/)
})
