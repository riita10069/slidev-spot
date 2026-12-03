// What harness/run.ts writes to test/e2e/out: measurements.json and
// summary.md, made from the measurements and the reporter's results.
import type { Result } from './reporter.ts'

export interface ImageSize {
  mb: number
  // What was measured: the image (docker could build it) or the contents
  // (the binary with the UI embedded, about all the image adds to its base).
  of: 'image' | 'contents'
}

export interface Measurements {
  target: 'image' | 'binary'
  started_at: string
  // From launching the product to the first 200 of /healthz.
  startup_seconds: number | null
  // From navigating to /decks/<id> to the deck's content showing inside
  // its frame, as suite/view.test.ts recorded it (harness/context.ts record).
  deck_open_seconds: number | null
  image_size: ImageSize | null
  tests: { passed: number; failed: number; skipped: number }
  duration_seconds: number
  failures: { name: string; file?: string; error: string }[]
  // Why the run failed before or around the tests (build, start, cleanup).
  errors: string[]
}

// One line of `make -s image-size`: `<N>MB image` or `<N>MB contents`.
export function parseImageSize(line: string): ImageSize | null {
  const m = /^(\d+(?:\.\d+)?)MB (image|contents)$/.exec(line.trim())
  return m ? { mb: Number(m[1]), of: m[2] as ImageSize['of'] } : null
}

// The reporter's JSON lines; a line that is not one is skipped.
export function parseResults(jsonl: string): Result[] {
  const out: Result[] = []
  for (const line of jsonl.split('\n')) {
    if (line.trim() === '') continue
    try {
      const r = JSON.parse(line) as Result
      if ((r.status === 'pass' || r.status === 'fail' || r.status === 'skip') && typeof r.name === 'string') out.push(r)
    } catch {
      // not a result line
    }
  }
  return out
}

// The lines tests wrote with record(): {"name": ..., "value": <number>}.
// A later line of the same name wins; a line that is not one is skipped.
export function parseRecorded(jsonl: string): Record<string, number> {
  const out: Record<string, number> = {}
  for (const line of jsonl.split('\n')) {
    if (line.trim() === '') continue
    try {
      const r = JSON.parse(line) as { name?: unknown; value?: unknown }
      if (typeof r.name === 'string' && typeof r.value === 'number' && Number.isFinite(r.value)) out[r.name] = r.value
    } catch {
      // not a recorded line
    }
  }
  return out
}

export function tally(results: Result[]): Measurements['tests'] {
  const n = (s: Result['status']) => results.filter((r) => r.status === s).length
  return { passed: n('pass'), failed: n('fail'), skipped: n('skip') }
}

// A run passed when nothing went wrong around the tests, at least one test
// ran, and none failed.
export function passed(m: Measurements): boolean {
  return m.errors.length === 0 && m.tests.failed === 0 && m.tests.passed > 0
}

const cell = (s: string) => s.replace(/\s+/g, ' ').replace(/\|/g, '\\|').trim()

export function summaryMarkdown(m: Measurements): string {
  const size = m.image_size === null ? 'not measured' : `${m.image_size.mb} MB (${m.image_size.of})`
  const startup = m.startup_seconds === null ? 'did not start' : `${m.startup_seconds.toFixed(2)} s`
  const deckOpen = m.deck_open_seconds === null ? 'not measured' : `${m.deck_open_seconds.toFixed(2)} s`
  const lines = [
    `### End-to-end tests (${m.target}): ${passed(m) ? 'passed' : 'failed'}`,
    '',
    '| Measurement | Value |',
    '|---|---|',
    `| Tests | ${m.tests.passed} passed, ${m.tests.failed} failed, ${m.tests.skipped} skipped |`,
    `| Startup (launch to first 200 of /healthz) | ${startup} |`,
    `| Deck open (navigation to the deck's content in its frame) | ${deckOpen} |`,
    `| Image size | ${size} |`,
    `| Duration | ${m.duration_seconds.toFixed(1)} s |`,
  ]
  if (m.errors.length > 0) {
    lines.push('', '#### Errors', '', ...m.errors.map((e) => `- ${cell(e)}`))
  }
  if (m.failures.length > 0) {
    lines.push('', '#### Failed tests', '', '| Test | File | Error |', '|---|---|---|')
    for (const f of m.failures) lines.push(`| ${cell(f.name)} | ${cell(f.file ?? '')} | ${cell(f.error.split('\n')[0] ?? '')} |`)
  }
  return `${lines.join('\n')}\n`
}
