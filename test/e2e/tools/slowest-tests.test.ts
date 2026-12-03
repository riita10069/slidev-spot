import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'

import { goOutput, goTimings, junitTimings, markdownTable, report, slowest, vitestTimings } from './slowest-tests.ts'

const script = fileURLToPath(new URL('./slowest-tests.ts', import.meta.url))

// The commands run here never write to the step summary of the run around
// them (CI's, or make test-timed's).
const { GITHUB_STEP_SUMMARY: _, ...envWithoutSummary } = process.env

// go test -json ./... of a module with a failing package (example.com/m),
// a passing one and one that does not compile, captured with Go 1.26 (Time
// left out), plus a slow test TestSlow written by hand.
const goReport = [
  '{"Action":"start","Package":"example.com/m"}',
  '{"Action":"run","Package":"example.com/m","Test":"TestBad"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad","Output":"=== RUN   TestBad\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad","Output":"    a_test.go:6: parent log\\n"}',
  '{"Action":"run","Package":"example.com/m","Test":"TestBad/ok"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/ok","Output":"=== RUN   TestBad/ok\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/ok","Output":"    a_test.go:7: passed sub\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/ok","Output":"--- PASS: TestBad/ok (0.00s)\\n"}',
  '{"Action":"pass","Package":"example.com/m","Test":"TestBad/ok","Elapsed":0}',
  '{"Action":"run","Package":"example.com/m","Test":"TestBad/no"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/no","Output":"=== RUN   TestBad/no\\n"}',
  '{"Action":"run","Package":"example.com/m","Test":"TestBad/no/deep"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/no/deep","Output":"=== RUN   TestBad/no/deep\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/no/deep","Output":"    a_test.go:9: deep fail\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/no/deep","Output":"--- FAIL: TestBad/no/deep (0.00s)\\n"}',
  '{"Action":"fail","Package":"example.com/m","Test":"TestBad/no/deep","Elapsed":0}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/no","Output":"    a_test.go:10: want 1, got 2\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad/no","Output":"--- FAIL: TestBad/no (0.00s)\\n"}',
  '{"Action":"fail","Package":"example.com/m","Test":"TestBad/no","Elapsed":0}',
  '{"Action":"output","Package":"example.com/m","Test":"TestBad","Output":"--- FAIL: TestBad (0.00s)\\n"}',
  '{"Action":"fail","Package":"example.com/m","Test":"TestBad","Elapsed":0}',
  '{"Action":"run","Package":"example.com/m","Test":"TestGood"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestGood","Output":"=== RUN   TestGood\\n"}',
  '{"Action":"output","Package":"example.com/m","Test":"TestGood","Output":"--- PASS: TestGood (0.00s)\\n"}',
  '{"Action":"pass","Package":"example.com/m","Test":"TestGood","Elapsed":0}',
  '{"Action":"output","Package":"example.com/m","Output":"FAIL\\n"}',
  '{"Action":"output","Package":"example.com/m","Output":"FAIL\\texample.com/m\\t0.001s\\n"}',
  '{"Action":"fail","Package":"example.com/m","Elapsed":0.001}',
  '{"Action":"start","Package":"example.com/m/b"}',
  '{"Action":"run","Package":"example.com/m/b","Test":"TestQuick"}',
  '{"Action":"output","Package":"example.com/m/b","Test":"TestQuick","Output":"=== RUN   TestQuick\\n"}',
  '{"Action":"output","Package":"example.com/m/b","Test":"TestQuick","Output":"    b_test.go:3: quiet\\n"}',
  '{"Action":"output","Package":"example.com/m/b","Test":"TestQuick","Output":"--- PASS: TestQuick (0.00s)\\n"}',
  '{"Action":"pass","Package":"example.com/m/b","Test":"TestQuick","Elapsed":0}',
  '{"Action":"run","Package":"example.com/m/b","Test":"TestSlow"}',
  '{"Action":"run","Package":"example.com/m/b","Test":"TestSlow/sub"}',
  '{"Action":"pass","Package":"example.com/m/b","Test":"TestSlow/sub","Elapsed":2.5}',
  '{"Action":"pass","Package":"example.com/m/b","Test":"TestSlow","Elapsed":2.6}',
  '{"Action":"output","Package":"example.com/m/b","Output":"PASS\\n"}',
  '{"Action":"output","Package":"example.com/m/b","Output":"ok  \\texample.com/m/b\\t0.001s\\n"}',
  '{"Action":"pass","Package":"example.com/m/b","Elapsed":0.001}',
  '{"ImportPath":"example.com/m/c [example.com/m/c.test]","Action":"build-output","Output":"# example.com/m/c [example.com/m/c.test]\\n"}',
  '{"ImportPath":"example.com/m/c [example.com/m/c.test]","Action":"build-output","Output":"c/c.go:3:1: syntax error: unexpected EOF, expected }\\n"}',
  '{"ImportPath":"example.com/m/c [example.com/m/c.test]","Action":"build-fail"}',
  '{"Action":"start","Package":"example.com/m/c"}',
  '{"Action":"output","Package":"example.com/m/c","Output":"FAIL\\texample.com/m/c [build failed]\\n"}',
  '{"Action":"fail","Package":"example.com/m/c","Elapsed":0,"FailedBuild":"example.com/m/c [example.com/m/c.test]"}',
  'not an event',
].join('\n')

const uiReport = JSON.stringify({
  numTotalTests: 3,
  testResults: [
    {
      name: '/repo/ui/src/router.test.ts',
      assertionResults: [
        { ancestorTitles: ['router guard'], fullName: 'router guard signs in', title: 'signs in', duration: 1500 },
        { ancestorTitles: [], fullName: 'skipped one', title: 'skipped one', duration: null },
      ],
    },
    { name: '/repo/ui/src/App.test.ts', assertionResults: [{ fullName: 'renders | pipes', title: 'renders', duration: 40 }] },
  ],
})

// As node's junit reporter writes it, '>' unescaped in an attribute.
const cliReport = `<?xml version="1.0" encoding="utf-8"?>
<testsuites>
	<testcase name="a > b is kept" time="0.300000" classname="test" file="/repo/cli/test/main.test.ts"/>
	<testsuite name="search &amp; find" time="3.2" disabled="0" errors="0" tests="2" failures="1" skipped="0" hostname="h">
		<testcase name="finds" time="3.000000" classname="test" file="/repo/cli/test/search.test.ts"/>
		<testcase name="fails" time="0.200000" classname="test" file="/repo/cli/test/search.test.ts">
			<failure type="testCodeFailure" message="boom">boom</failure>
		</testcase>
	</testsuite>
	<!-- tests 3 -->
</testsuites>
`

test('go: top-level tests with their package and elapsed seconds', () => {
  assert.deepEqual(goTimings(goReport), [
    { runner: 'go', name: 'example.com/m TestBad', seconds: 0 },
    { runner: 'go', name: 'example.com/m TestGood', seconds: 0 },
    { runner: 'go', name: 'example.com/m/b TestQuick', seconds: 0 },
    { runner: 'go', name: 'example.com/m/b TestSlow', seconds: 2.6 },
  ])
})

// What go test ./... printed for the same module on stdout, and the
// compiler's errors it printed on stderr, where they came.
test('go: the output without -json, failures indented under their parents', () => {
  assert.equal(
    goOutput(goReport),
    [
      '--- FAIL: TestBad (0.00s)\n',
      '    a_test.go:6: parent log\n',
      '    --- FAIL: TestBad/no (0.00s)\n',
      '        --- FAIL: TestBad/no/deep (0.00s)\n',
      '            a_test.go:9: deep fail\n',
      '        a_test.go:10: want 1, got 2\n',
      'FAIL\n',
      'FAIL\texample.com/m\t0.001s\n',
      'ok  \texample.com/m/b\t0.001s\n',
      '# example.com/m/c [example.com/m/c.test]\n',
      'c/c.go:3:1: syntax error: unexpected EOF, expected }\n',
      'FAIL\texample.com/m/c [build failed]\n',
    ].join(''),
  )
})

// go test -json of subtests named with a slash: in TestP, t.Run("a") passes
// and t.Run("a/b") (TestP/a/b, one level below TestP) fails; in TestY,
// t.Run("a") holds t.Run("b/c"), which fails. The expected text is what go
// test printed.
test('go: failed subtests whose names have a slash', () => {
  const report = [
    '{"Action":"output","Package":"example.com/s","Test":"TestP","Output":"=== RUN   TestP\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/a","Output":"=== RUN   TestP/a\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/a","Output":"    s_test.go:6: a passes\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/a","Output":"--- PASS: TestP/a (0.00s)\\n"}',
    '{"Action":"pass","Package":"example.com/s","Test":"TestP/a","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/a/b","Output":"=== RUN   TestP/a/b\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/a/b","Output":"    s_test.go:7: slash fail\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/a/b","Output":"--- FAIL: TestP/a/b (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP/a/b","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP","Output":"--- FAIL: TestP (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY","Output":"=== RUN   TestY\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY/a","Output":"=== RUN   TestY/a\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY/a/b/c","Output":"=== RUN   TestY/a/b/c\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY/a/b/c","Output":"    s_test.go:12: deep slash fail\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY/a/b/c","Output":"--- FAIL: TestY/a/b/c (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestY/a/b/c","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY/a","Output":"--- FAIL: TestY/a (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestY/a","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestY","Output":"--- FAIL: TestY (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestY","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\n"}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\texample.com/s\\t0.001s\\n"}',
    '{"Action":"fail","Package":"example.com/s","Elapsed":0.002}',
  ].join('\n')
  assert.equal(
    goOutput(report),
    [
      '--- FAIL: TestP (0.00s)\n',
      '    --- FAIL: TestP/a/b (0.00s)\n',
      '        s_test.go:7: slash fail\n',
      '--- FAIL: TestY (0.00s)\n',
      '    --- FAIL: TestY/a (0.00s)\n',
      '        --- FAIL: TestY/a/b/c (0.00s)\n',
      '            s_test.go:12: deep slash fail\n',
      'FAIL\n',
      'FAIL\texample.com/s\t0.001s\n',
    ].join(''),
  )
})

// go test -json of TestW, where t.Run("p") fails and then its sibling
// t.Run("p/s") (named like p's child) fails too. The expected text is what go
// test printed.
test('go: a failed subtest named like the child of a sibling that has ended', () => {
  const report = [
    '{"Action":"output","Package":"example.com/s","Test":"TestW","Output":"=== RUN   TestW\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW/p","Output":"=== RUN   TestW/p\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW/p","Output":"    s_test.go:6: p fails\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW/p","Output":"--- FAIL: TestW/p (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestW/p","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW/p/s","Output":"=== RUN   TestW/p/s\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW/p/s","Output":"    s_test.go:7: p/s fails\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW/p/s","Output":"--- FAIL: TestW/p/s (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestW/p/s","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestW","Output":"--- FAIL: TestW (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestW","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\n"}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\texample.com/s\\t0.001s\\n"}',
    '{"Action":"fail","Package":"example.com/s","Elapsed":0.001}',
  ].join('\n')
  assert.equal(
    goOutput(report),
    [
      '--- FAIL: TestW (0.00s)\n',
      '    --- FAIL: TestW/p (0.00s)\n',
      '        s_test.go:6: p fails\n',
      '    --- FAIL: TestW/p/s (0.00s)\n',
      '        s_test.go:7: p/s fails\n',
      'FAIL\n',
      'FAIL\texample.com/s\t0.001s\n',
    ].join(''),
  )
})

// The same with both subtests calling t.Parallel(): p is paused, not ended,
// when p/s starts.
test('go: a failed parallel subtest named like the child of a paused sibling', () => {
  const report = [
    '{"Action":"output","Package":"example.com/s","Test":"TestP","Output":"=== RUN   TestP\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"=== RUN   TestP/p\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"=== PAUSE TestP/p\\n"}',
    '{"Action":"pause","Package":"example.com/s","Test":"TestP/p"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"=== RUN   TestP/p/s\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"=== PAUSE TestP/p/s\\n"}',
    '{"Action":"pause","Package":"example.com/s","Test":"TestP/p/s"}',
    '{"Action":"cont","Package":"example.com/s","Test":"TestP/p"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"=== CONT  TestP/p\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"    s_test.go:6: p fails\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"--- FAIL: TestP/p (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP/p","Elapsed":0}',
    '{"Action":"cont","Package":"example.com/s","Test":"TestP/p/s"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"=== CONT  TestP/p/s\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"    s_test.go:7: p/s fails\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"--- FAIL: TestP/p/s (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP/p/s","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP","Output":"--- FAIL: TestP (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\n"}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\texample.com/s\\t0.001s\\n"}',
    '{"Action":"fail","Package":"example.com/s","Elapsed":0.001}',
  ].join('\n')
  assert.equal(
    goOutput(report),
    [
      '--- FAIL: TestP (0.00s)\n',
      '    --- FAIL: TestP/p (0.00s)\n',
      '        s_test.go:6: p fails\n',
      '    --- FAIL: TestP/p/s (0.00s)\n',
      '        s_test.go:7: p/s fails\n',
      'FAIL\n',
      'FAIL\texample.com/s\t0.001s\n',
    ].join(''),
  )
})

// go test -json of a parallel TestP/p that logs, starts a parallel subtest s
// and fails; s fails too and runs after p's function returns, so go test
// prints it after p's lines.
test('go: a failed parallel subtest comes after its parent\'s lines', () => {
  const report = [
    '{"Action":"run","Package":"example.com/s","Test":"TestP"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP","Output":"=== RUN   TestP\\n"}',
    '{"Action":"run","Package":"example.com/s","Test":"TestP/p"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"=== RUN   TestP/p\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"=== PAUSE TestP/p\\n"}',
    '{"Action":"pause","Package":"example.com/s","Test":"TestP/p"}',
    '{"Action":"cont","Package":"example.com/s","Test":"TestP/p"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"=== CONT  TestP/p\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"    s_test.go:8: p log\\n"}',
    '{"Action":"run","Package":"example.com/s","Test":"TestP/p/s"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"=== RUN   TestP/p/s\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"=== PAUSE TestP/p/s\\n"}',
    '{"Action":"pause","Package":"example.com/s","Test":"TestP/p/s"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"    s_test.go:10: p fails\\n"}',
    '{"Action":"cont","Package":"example.com/s","Test":"TestP/p/s"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"=== CONT  TestP/p/s\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"    s_test.go:9: s fails\\n"}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p/s","Output":"--- FAIL: TestP/p/s (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP/p/s","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP/p","Output":"--- FAIL: TestP/p (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP/p","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Test":"TestP","Output":"--- FAIL: TestP (0.00s)\\n"}',
    '{"Action":"fail","Package":"example.com/s","Test":"TestP","Elapsed":0}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\n"}',
    '{"Action":"output","Package":"example.com/s","Output":"FAIL\\texample.com/s\\t0.001s\\n"}',
    '{"Action":"fail","Package":"example.com/s","Elapsed":0.001}',
  ].join('\n')
  assert.equal(
    goOutput(report),
    [
      '--- FAIL: TestP (0.00s)\n',
      '    --- FAIL: TestP/p (0.00s)\n',
      '        s_test.go:8: p log\n',
      '        s_test.go:10: p fails\n',
      '        --- FAIL: TestP/p/s (0.00s)\n',
      '            s_test.go:9: s fails\n',
      'FAIL\n',
      'FAIL\texample.com/s\t0.001s\n',
    ].join(''),
  )
})

test('ui: vitest tests with their file, in seconds', () => {
  assert.deepEqual(vitestTimings(uiReport), [
    { runner: 'ui', name: 'router.test.ts > router guard signs in', seconds: 1.5 },
    { runner: 'ui', name: 'router.test.ts > skipped one', seconds: 0 },
    { runner: 'ui', name: 'App.test.ts > renders | pipes', seconds: 0.04 },
  ])
})

test('cli: junit test cases with their file and suite', () => {
  assert.deepEqual(junitTimings(cliReport), [
    { runner: 'cli', name: 'main.test.ts > a > b is kept', seconds: 0.3 },
    { runner: 'cli', name: 'search.test.ts > search & find > finds', seconds: 3 },
    { runner: 'cli', name: 'search.test.ts > search & find > fails', seconds: 0.2 },
  ])
})

test('slowest sorts by seconds and keeps n', () => {
  const all = [...goTimings(goReport), ...vitestTimings(uiReport), ...junitTimings(cliReport)]
  assert.deepEqual(
    slowest(all, 3).map((t) => t.name),
    ['search.test.ts > search & find > finds', 'example.com/m/b TestSlow', 'router.test.ts > router guard signs in'],
  )
  assert.equal(slowest(all).length, 10)
  assert.equal(all[0]?.name, 'example.com/m TestBad') // the input keeps its order
})

test('markdown table escapes pipes', () => {
  assert.equal(
    markdownTable([{ runner: 'ui', name: 'a | b', seconds: 1.234 }]),
    '| Runner | Test | Seconds |\n| --- | --- | ---: |\n| ui | a \\| b | 1.23 |\n',
  )
})

function withDir(fn: (dir: string) => void): void {
  const dir = mkdtempSync(join(tmpdir(), 'slowest-tests-'))
  try {
    fn(dir)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

test('report reads the three files and leaves out a missing one', () => {
  withDir((dir) => {
    writeFileSync(join(dir, 'go.jsonl'), goReport)
    writeFileSync(join(dir, 'cli.xml'), cliReport)
    const table = report(dir, 2)
    assert.equal(
      table,
      '### Slowest 2 tests\n\n| Runner | Test | Seconds |\n| --- | --- | ---: |\n' +
        '| cli | search.test.ts > search & find > finds | 3.00 |\n| go | example.com/m/b TestSlow | 2.60 |\n',
    )
  })
})

test('the command prints the table and appends it to the step summary', () => {
  withDir((dir) => {
    writeFileSync(join(dir, 'ui.json'), uiReport)
    const summary = join(dir, 'summary.md')
    writeFileSync(summary, 'before\n')
    const out = execFileSync(process.execPath, [script, dir], {
      encoding: 'utf8',
      env: { ...envWithoutSummary, GITHUB_STEP_SUMMARY: summary },
      stdio: ['ignore', 'pipe', 'ignore'],
    })
    assert.match(out, /^### Slowest 3 tests\n/)
    assert.match(out, /\| ui \| router\.test\.ts > router guard signs in \| 1\.50 \|/)
    assert.equal(readFileSync(summary, 'utf8'), `before\n${out}\n`)
  })
})

test('the command prints the go output and refuses other arguments', () => {
  withDir((dir) => {
    const file = join(dir, 'go.jsonl')
    writeFileSync(file, goReport)
    const out = execFileSync(process.execPath, [script, '--go-output', file], { encoding: 'utf8', env: envWithoutSummary })
    assert.equal(out, goOutput(goReport))
    const bad = spawnSync(process.execPath, [script], { encoding: 'utf8', env: envWithoutSummary })
    assert.equal(bad.status, 2)
    assert.match(bad.stderr, /^usage: /)
  })
})

test('the command runs through a symlink too', () => {
  withDir((dir) => {
    writeFileSync(join(dir, 'ui.json'), uiReport)
    const link = join(dir, 'link.ts')
    symlinkSync(script, link)
    const out = execFileSync(process.execPath, [link, dir], {
      encoding: 'utf8',
      env: envWithoutSummary,
      stdio: ['ignore', 'pipe', 'ignore'],
    })
    assert.match(out, /^### Slowest 3 tests\n/)
  })
})
