import assert from 'node:assert/strict'
import { readFileSync, statSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'

import { repo } from '../harness/launch.ts'
import { parse, totalMs } from './readme-assets/animated-webp.ts'
import { assetsDir, demoBudgetBytes, demoFile, demoMaxMs, demoProblems, deviceScaleFactor, languages, viewport } from './readme-assets/matrix.ts'
import { runTimed } from './readme-assets/shared.ts'
import { gap, lines, palette, terminalFrames, terminalPage, terminalTiming, type Line } from './readme-assets/terminal.ts'

test('palette takes the light colours of the first :root block of tokens.css', () => {
  const p = palette(readFileSync(join(repo, 'ui/src/styles/tokens.css'), 'utf8'))
  assert.deepEqual(p, { bg: '#f6f6f7', surface: '#ffffff', border: '#e1e1e5', text: '#18181b', muted: '#52525b', subtle: '#71717a', accent: '#4f46e5' })
  assert.throws(() => palette('.x { --color-bg: #000000; }'), /no :root block/)
  assert.throws(() => palette(':root { --color-bg: #000000; }'), /no --color-surface/)
})

test('lines splits each stream at its newlines and times a line by its newline', () => {
  const got = lines(
    [
      { stream: 'stderr', chunk: 'npm warn exec one\nslidev-', atMs: 400 },
      { stream: 'stdout', chunk: 'http://x/decks/1', atMs: 650 },
      { stream: 'stderr', chunk: 'spot: \x1b[1mpublished\x1b[0m\r\n', atMs: 700 },
      { stream: 'stdout', chunk: '\n', atMs: 710 },
    ],
    900,
  )
  assert.deepEqual(got, [
    { kind: 'stderr', text: 'npm warn exec one', atMs: 400 },
    { kind: 'stderr', text: 'slidev-spot: published', atMs: 700 },
    { kind: 'stdout', text: 'http://x/decks/1', atMs: 710 },
  ])
  assert.deepEqual(lines([{ stream: 'stdout', chunk: 'no newline', atMs: 5 }], 20), [{ kind: 'stdout', text: 'no newline', atMs: 20 }])
})

test('terminalFrames types each command, then shows each line after its real pause, kept within bounds', () => {
  const out: Line[] = [
    { kind: 'stderr', text: 'a', atMs: 5000 },
    { kind: 'stderr', text: 'b', atMs: 5100 },
    { kind: 'stdout', text: 'c', atMs: 6000 },
  ]
  const frames = terminalFrames(['one', 'two'], out)
  assert.deepEqual(
    frames.map((f) => [f.lines.map((l) => l.text).join(','), f.prompt, f.durationMs]),
    [
      ['', true, terminalTiming.prompt],
      ['one', false, terminalTiming.command],
      // The first line came after 5 s: the wait is cut to maxGap.
      ['one,two', false, terminalTiming.maxGap],
      // 100 ms is raised to minGap, 900 ms stays.
      ['one,two,a', false, terminalTiming.minGap],
      ['one,two,a,b', false, 900],
      ['one,two,a,b,c', true, terminalTiming.end],
    ],
  )
  assert.equal(gap(10), terminalTiming.minGap)
  assert.equal(gap(99_999), terminalTiming.maxGap)
  assert.deepEqual(
    terminalFrames(['x'], []).map((f) => [f.lines.length, f.prompt, f.durationMs]),
    [
      [0, true, terminalTiming.prompt],
      [1, false, terminalTiming.command],
      [1, true, terminalTiming.end],
    ],
  )
})

test('terminalPage draws the lines escaped, in the palette, with a monospace font', () => {
  const p = palette(readFileSync(join(repo, 'ui/src/styles/tokens.css'), 'utf8'))
  const html = terminalPage(p, '~/deck', 'deck $', {
    lines: [
      { kind: 'command', text: 'export X="$Y" <b>', atMs: 0 },
      { kind: 'stderr', text: 'warn & more', atMs: 1 },
    ],
    prompt: true,
    durationMs: 1,
  })
  assert.ok(html.includes('export X=&quot;$Y&quot; &lt;b&gt;'))
  assert.ok(html.includes('<div class="line stderr">warn &amp; more</div>'))
  assert.match(html, /font-family: ui-monospace,[^;]*monospace;/)
  for (const m of html.matchAll(/#[0-9a-f]{6}\b/gi)) assert.ok(Object.values(p).includes(m[0].toLowerCase()), `${m[0]} is in the palette`)
  // One cursor: on the waiting prompt, not after the typed command.
  assert.equal(html.split('class="cursor"').length - 1, 1)
})

test('demoProblems names a demo over 5 MB or longer than 15 s', () => {
  assert.equal(demoBudgetBytes, 5_000_000)
  assert.equal(demoMaxMs, 15_000)
  assert.deepEqual(demoProblems('d.webp', 5_000_000, 15_000), [])
  assert.deepEqual(demoProblems('d.webp', 5_000_001, 15_001), ['d.webp is 5.00 MB, over the budget of 5 MB', 'd.webp lasts 15.0 s, longer than 15 s'])
  assert.equal(demoFile('ja'), 'demo-ja.webp')
})

test('the committed demos are animations at the stills’ size, within 15 s and 5 MB', () => {
  for (const { lang } of languages) {
    const file = join(repo, assetsDir, demoFile(lang))
    const a = parse(readFileSync(file))
    assert.deepEqual([a.width, a.height], [viewport.width * deviceScaleFactor, viewport.height * deviceScaleFactor], lang)
    assert.ok(a.frames.length >= 10, `${lang}: ${a.frames.length} frames`)
    assert.ok(a.frames.every((f) => !f.blend && f.x === 0 && f.y === 0 && f.width === a.width && f.height === a.height), `${lang}: full frames`)
    assert.deepEqual(demoProblems(demoFile(lang), statSync(file).size, totalMs(a)), [])
    assert.equal(a.loops, 0, `${lang}: plays for ever`)
  }
})

test('runTimed returns what the commands wrote, in order, with times', async () => {
  const got = await runTimed(['echo one', 'echo two >&2', 'sleep 0.2', 'echo three'], tmpdir(), process.env, [])
  assert.deepEqual(
    lines(got.output, got.endMs).map((l) => [l.kind, l.text]),
    [
      ['stdout', 'one'],
      ['stderr', 'two'],
      ['stdout', 'three'],
    ],
  )
  const three = got.output.find((o) => o.chunk.includes('three'))
  assert.ok(three !== undefined && three.atMs >= 200 && three.atMs <= got.endMs, 'three came after the pause')
})

// Whether the process runs: it exists and is not a zombie that nobody has
// reaped yet (Linux).
function running(pid: number): boolean {
  try {
    process.kill(pid, 0)
  } catch {
    return false
  }
  try {
    return readFileSync(`/proc/${pid}/stat`, 'utf8').split(') ')[1]?.[0] !== 'Z'
  } catch {
    return false
  }
}

test('runTimed hides the secrets in its errors and kills the whole group on time', async () => {
  const env = { ...process.env, SECRET: 'hunter2-secret' }
  await assert.rejects(runTimed(['echo "token $SECRET" >&2', 'exit 3'], tmpdir(), env, ['hunter2-secret']), (err: Error) => {
    assert.match(err.message, /exited with 3: token <secret>/)
    assert.doesNotMatch(err.message, /hunter2/)
    return true
  })
  // A grandchild that holds the pipes, as npx and the CLI do.
  let pid = 0
  const started = performance.now()
  await assert.rejects(runTimed(['(sleep 30; echo late) &', 'echo "pid $! $SECRET"', 'wait'], tmpdir(), env, ['hunter2-secret'], 300), (err: Error) => {
    assert.match(err.message, /did not end within 0.3 s: pid \d+ <secret>/)
    pid = Number(/pid (\d+)/.exec(err.message)?.[1])
    return true
  })
  assert.ok(performance.now() - started < 5000, 'it failed at the timeout')
  await new Promise((r) => setTimeout(r, 100))
  assert.ok(pid > 0)
  assert.equal(running(pid), false, 'the subshell is gone')
})
