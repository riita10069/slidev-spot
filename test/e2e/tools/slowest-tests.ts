// Reports of `make test TEST_REPORT_DIR=<dir>` (see the Makefile) and what
// make test-timed prints from them. Run by node with type stripping, without
// dependencies:
//
//   node slowest-tests.ts <dir>             the 10 slowest tests of
//                                           <dir>/go.jsonl, ui.json and
//                                           cli.xml as a markdown table, also
//                                           appended to $GITHUB_STEP_SUMMARY
//   node slowest-tests.ts --go-output <f>   the output `go test` would have
//                                           printed without -json, from <f>
import { appendFileSync, readFileSync, realpathSync } from 'node:fs'
import { basename, join } from 'node:path'
import { pathToFileURL } from 'node:url'

export type Runner = 'go' | 'ui' | 'cli'

export interface Timing {
  runner: Runner
  name: string
  seconds: number
}

interface GoEvent {
  Action?: string
  Package?: string
  ImportPath?: string
  Test?: string
  Elapsed?: number
  Output?: string
}

function goEvents(jsonl: string): GoEvent[] {
  const events: GoEvent[] = []
  for (const line of jsonl.split('\n')) {
    // go test writes non-JSON lines too (for example when a test binary
    // writes to its stdout without a newline); those are not events.
    if (!line.startsWith('{')) continue
    try {
      const value: unknown = JSON.parse(line)
      if (typeof value === 'object' && value !== null) events.push(value as GoEvent)
    } catch {
      // not an event
    }
  }
  return events
}

// Top-level tests only: a parent's time already holds its subtests'.
export function goTimings(jsonl: string): Timing[] {
  const timings: Timing[] = []
  for (const e of goEvents(jsonl)) {
    if ((e.Action !== 'pass' && e.Action !== 'fail') || !e.Test || e.Test.includes('/')) continue
    timings.push({ runner: 'go', name: `${e.Package ?? ''} ${e.Test}`.trim(), seconds: e.Elapsed ?? 0 })
  }
  return timings
}

// What `go test ./...` prints without -json: the line of each package, and
// each failed top-level test with its failed subtests, indented by depth (the
// passed subtests and the === lines of -v are left out). go test -json gives
// each test's lines unindented and its --- header after its subtests' lines,
// so they are put back in a tree first. The compiler's errors (on go test's
// stderr without -json) come in the order they arrive.
interface GoTestNode {
  header: string
  items: (string | GoTestNode)[]
  failed: boolean
  // Ended, or paused by t.Parallel() and not yet continued: running none of
  // its code, so it cannot start a subtest.
  idle: boolean
  // Has called t.Parallel().
  parallel: boolean
}

// The tree is made from the names, which can mislead: t.Run("a/b") in TestX
// is TestX/a/b, one level below TestX, but is named like a child of TestX/a
// (a made-up node, or the sibling t.Run("a")). When a subtest starts, its
// parent is running its code, while each earlier sibling has either ended or
// paused in t.Parallel(); so a name parent that is idle then is passed over.
// A node that did not fail itself prints only its failed children, at its own
// depth. Its own lines and sequential subtests come in the order they came;
// parallel subtests run after the test's function returns, so they come
// after those, in the order they started.
function renderGoTest(node: GoTestNode, depth: number): string {
  const indent = '    '.repeat(depth)
  const childDepth = node.failed ? depth + 1 : depth
  let out = node.failed ? indent + node.header : ''
  for (const item of node.items) {
    if (typeof item === 'string') out += node.failed ? indent + item : ''
    else if (!item.parallel) out += renderGoTest(item, childDepth)
  }
  for (const item of node.items) {
    if (typeof item !== 'string' && item.parallel) out += renderGoTest(item, childDepth)
  }
  return out
}

export function goOutput(jsonl: string): string {
  const tests = new Map<string, GoTestNode>()
  const node = (pkg: string, test: string): GoTestNode => {
    const key = `${pkg} ${test}`
    let n = tests.get(key)
    if (!n) {
      n = { header: '', items: [], failed: false, idle: false, parallel: false }
      tests.set(key, n)
      let parent = test
      while (parent.lastIndexOf('/') > 0) {
        parent = parent.slice(0, parent.lastIndexOf('/'))
        if (tests.get(`${pkg} ${parent}`)?.idle) continue
        node(pkg, parent).items.push(n)
        break
      }
    }
    return n
  }
  let out = ''
  for (const e of goEvents(jsonl)) {
    const pkg = e.Package ?? ''
    if (e.Action === 'build-output') {
      out += e.Output ?? ''
    } else if (e.Test && e.Action === 'output' && e.Output !== undefined) {
      const n = node(pkg, e.Test)
      if (/^--- (FAIL|PASS|SKIP): /.test(e.Output)) n.header = e.Output
      else if (!/^=== (RUN|PAUSE|CONT|NAME)\b/.test(e.Output)) n.items.push(e.Output)
    } else if (e.Test && e.Action === 'run') {
      node(pkg, e.Test)
    } else if (e.Test && e.Action === 'pause') {
      const n = node(pkg, e.Test)
      n.idle = true
      n.parallel = true
    } else if (e.Test && e.Action === 'cont') {
      node(pkg, e.Test).idle = false
    } else if (e.Test && (e.Action === 'pass' || e.Action === 'skip' || e.Action === 'fail')) {
      const n = node(pkg, e.Test)
      n.failed = e.Action === 'fail'
      n.idle = true
      if (n.failed && !e.Test.includes('/')) out += renderGoTest(n, 0)
    } else if (!e.Test && e.Action === 'output' && e.Output !== undefined) {
      if (e.Output !== 'PASS\n' && !e.Output.startsWith('=== ')) out += e.Output
    }
  }
  return out
}

interface VitestReport {
  testResults?: { name?: string; assertionResults?: { fullName?: string; title?: string; duration?: number | null }[] }[]
}

export function vitestTimings(json: string): Timing[] {
  const report = JSON.parse(json) as VitestReport
  const timings: Timing[] = []
  for (const file of report.testResults ?? []) {
    for (const t of file.assertionResults ?? []) {
      const name = t.fullName ?? t.title ?? ''
      timings.push({
        runner: 'ui',
        name: file.name ? `${basename(file.name)} > ${name}` : name,
        seconds: (t.duration ?? 0) / 1000,
      })
    }
  }
  return timings
}

const entities: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" }

function unescapeXML(s: string): string {
  return s.replace(/&(#x[0-9a-fA-F]+|#[0-9]+|[a-z]+);/g, (whole, ref: string) => {
    if (ref.startsWith('#x')) return String.fromCodePoint(parseInt(ref.slice(2), 16))
    if (ref.startsWith('#')) return String.fromCodePoint(parseInt(ref.slice(1), 10))
    return entities[ref] ?? whole
  })
}

function attributes(tag: string): Map<string, string> {
  const attrs = new Map<string, string>()
  for (const m of tag.matchAll(/([\w:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')/g)) {
    attrs.set(m[1] ?? '', unescapeXML(m[2] ?? m[3] ?? ''))
  }
  return attrs
}

// JUnit XML of node's junit reporter: a testcase per test, inside a testsuite
// per describe(). Node writes '>' unescaped in attribute values, so tags are
// read with their quotes.
export function junitTimings(xml: string): Timing[] {
  const timings: Timing[] = []
  const suites: string[] = []
  const tags = /<(\/?)(testsuite|testcase)\b((?:[^>"']|"[^"]*"|'[^']*')*)>/g
  for (const m of xml.matchAll(tags)) {
    const [, closing, kind, rest = ''] = m
    const selfClosing = rest.endsWith('/')
    if (kind === 'testsuite') {
      if (closing) suites.pop()
      else if (!selfClosing) suites.push(attributes(rest).get('name') ?? '')
      continue
    }
    if (closing) continue
    const attrs = attributes(rest)
    const file = attrs.get('file')
    const name = [...suites, attrs.get('name') ?? ''].join(' > ')
    timings.push({
      runner: 'cli',
      name: file ? `${basename(file)} > ${name}` : name,
      seconds: Number(attrs.get('time') ?? 0) || 0,
    })
  }
  return timings
}

export function slowest(timings: Timing[], n = 10): Timing[] {
  return [...timings].sort((a, b) => b.seconds - a.seconds).slice(0, n)
}

function cell(s: string): string {
  return s.replace(/\\/g, '\\\\').replace(/\|/g, '\\|').replace(/\s+/g, ' ')
}

export function markdownTable(timings: Timing[]): string {
  const rows = timings.map((t) => `| ${t.runner} | ${cell(t.name)} | ${t.seconds.toFixed(2)} |`)
  return ['| Runner | Test | Seconds |', '| --- | --- | ---: |', ...rows].join('\n') + '\n'
}

// The table of the reports found in dir; a missing or unreadable report is
// named on stderr and left out, so a run that stopped early still gets a
// table of what did run.
export function report(dir: string, n = 10): string {
  const sources: [string, (text: string) => Timing[]][] = [
    ['go.jsonl', goTimings],
    ['ui.json', vitestTimings],
    ['cli.xml', junitTimings],
  ]
  const timings: Timing[] = []
  for (const [file, parse] of sources) {
    const path = join(dir, file)
    try {
      timings.push(...parse(readFileSync(path, 'utf8')))
    } catch (err) {
      process.stderr.write(`slowest-tests: skipping ${path}: ${(err as Error).message}\n`)
    }
  }
  // The title counts the rows shown: fewer than n when a run stopped early.
  const shown = slowest(timings, n)
  return `### Slowest ${shown.length} tests\n\n${markdownTable(shown)}`
}

function main(args: string[]): number {
  if (args[0] === '--go-output' && args[1] && args.length === 2) {
    process.stdout.write(goOutput(readFileSync(args[1], 'utf8')))
    return 0
  }
  if (args.length !== 1 || !args[0] || args[0].startsWith('-')) {
    process.stderr.write('usage: slowest-tests.ts <report dir> | --go-output <go.jsonl>\n')
    return 2
  }
  const table = report(args[0])
  process.stdout.write(table)
  const summary = process.env.GITHUB_STEP_SUMMARY
  if (summary) appendFileSync(summary, `${table}\n`)
  return 0
}

// The module's URL is its real path; argv[1] may go through a symlink.
if (process.argv[1] && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  process.exitCode = main(process.argv.slice(2))
}
