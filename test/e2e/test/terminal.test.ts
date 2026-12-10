import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { test } from 'node:test'

import { withEnv } from '../harness/product.ts'
import { onTerminal } from '../harness/terminal.ts'

// Says whether stdin and stderr are terminals, waits a little so that an
// answer typed too early would show before the question, then asks the way
// the CLI does (cli/src/prompt.ts: readline on stdin with the question on
// stderr, an end of input before the answer is no answer) and echoes what
// it got.
const asks = `
const { createInterface } = require('node:readline/promises')
process.stdout.write('stdin=' + Boolean(process.stdin.isTTY) + ' stderr=' + Boolean(process.stderr.isTTY) + '\\n')
setTimeout(() => {
  const rl = createInterface({ input: process.stdin, output: process.stderr })
  let answered = false
  rl.once('close', () => {
    if (!answered) { process.stdout.write('read:none\\n'); process.exit(1) }
  })
  rl.question('delete "Deck" (d1)? [y/N] ').then((got) => {
    answered = true
    process.stdout.write('read:' + JSON.stringify(got) + '\\n')
    process.exit(got === 'yes-please' ? 7 : 1)
  })
}, 300)
`

test('a command on the terminal is answered only after it asks, and its status comes back', async () => {
  const run = await onTerminal(process.execPath, ['-e', asks], { answer: 'yes-please', questionTimeoutMs: 10_000 })
  assert.equal(run.status, 7, run.output)
  assert.match(run.output, /stdin=true stderr=true\r\n/)
  const question = run.output.indexOf('[y/N]')
  const typed = run.output.indexOf('yes-please')
  assert.ok(question >= 0, run.output)
  // The terminal echoes what is typed when it is typed: an answer typed
  // before the question would show before it.
  assert.ok(typed > question, `the answer shows before the question: ${JSON.stringify(run.output)}`)
  assert.match(run.output, /read:"yes-please"/)
})

test('a command that never asks gets nothing typed, and input is closed after the wait', async () => {
  const silent = `
process.stdout.write('no question\\n')
process.stdin.setEncoding('utf8')
let got = ''
process.stdin.on('data', (chunk) => { got += chunk })
process.stdin.on('end', () => {
  process.stdout.write('read:' + JSON.stringify(got) + '\\n')
  process.exit(3)
})
`
  const started = performance.now()
  const run = await onTerminal(process.execPath, ['-e', silent], { answer: 'yes-please', questionTimeoutMs: 500 })
  assert.ok(performance.now() - started >= 500, 'input was closed before the wait was over')
  assert.equal(run.status, 3, run.output)
  assert.doesNotMatch(run.output, /yes-please/)
  assert.match(run.output, /read:""/)
})

test('a command that ends before the wait is over is not waited for', async () => {
  const started = performance.now()
  const run = await onTerminal(process.execPath, ['-e', 'process.stdout.write("done\\n"); process.exit(0)'], { answer: 'y', questionTimeoutMs: 30_000 })
  assert.ok(performance.now() - started < 15_000)
  assert.equal(run.status, 0)
  assert.equal(run.output, 'done\r\n')
})

// The check reads the processes' states in /proc (Linux, where make e2e runs).
const noProc = !existsSync('/proc/self/stat') && 'reads /proc, which this host has not'

test('a command that runs too long is killed, with what it started, and the run fails', { skip: noProc }, async () => {
  // A command that ignores the hangup of its terminal and starts a second
  // process in its process group that does too.
  const stuck = `
process.on('SIGHUP', () => {})
const child = require('node:child_process').spawn(process.execPath, ['-e', "process.on('SIGHUP', () => {}); setInterval(() => {}, 1000)"], { stdio: 'ignore' })
process.stdout.write('pids:' + process.pid + ',' + child.pid + '\\n')
setInterval(() => {}, 1000)
`
  const failed = await onTerminal(process.execPath, ['-e', stuck], { questionTimeoutMs: 200, timeoutMs: 4_000 }).then(
    (run) => assert.fail(`the run ended: ${JSON.stringify(run)}`),
    (err: Error) => err,
  )
  assert.match(failed.message, /did not end within 4 s/)
  const pids = /pids:(\d+),(\d+)/.exec(failed.message)
  assert.ok(pids !== null, failed.message)
  for (const pid of [pids[1], pids[2]]) {
    // Gone, or a zombie no one has reaped yet: either way not running.
    const state = await waitForEnd(Number(pid))
    assert.ok(state === 'gone' || state === 'Z', `process ${pid} is still ${state}`)
  }
})

// The state letter of the process in /proc/<pid>/stat once it is not
// running (gone or Z), or what it still is after 3 s.
async function waitForEnd(pid: number): Promise<string> {
  let state = 'gone'
  for (let i = 0; i < 30; i++) {
    try {
      state = readFileSync(`/proc/${pid}/stat`, 'utf8').replace(/^.*\) /s, '').charAt(0)
    } catch {
      return 'gone'
    }
    if (state === 'Z') return state
    await new Promise((r) => setTimeout(r, 100))
  }
  return state
}

test('without python3 the terminal fails with a clear error', async () => {
  await assert.rejects(onTerminal(process.execPath, ['-e', ''], { env: { PATH: '/nonexistent' } }), /needs python3/)
})

test('env changes replace variables and undefined removes them', () => {
  const env = withEnv({ LANG: 'en_US.UTF-8', LC_ALL: 'C', KEEP: '1' }, { LANG: 'ja_JP.UTF-8', LC_ALL: undefined, LC_MESSAGES: undefined })
  assert.deepEqual(env, { LANG: 'ja_JP.UTF-8', KEEP: '1' })
})
