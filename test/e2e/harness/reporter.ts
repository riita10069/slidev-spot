// A node:test reporter that writes one JSON line per finished test (suites
// left out) for harness/run.ts, which counts them and names the failures in
// summary.md:
//
//   {"status":"pass"|"fail"|"skip","name":"...","file":"...","seconds":1.2,"error":"..."}
//
// run.ts passes it to `node --test` with --test-reporter next to spec.
export interface Result {
  status: 'pass' | 'fail' | 'skip'
  name: string
  file?: string
  seconds: number
  error?: string
}

interface Data {
  name: string
  file?: string
  skip?: boolean | string
  todo?: boolean | string
  details: { duration_ms: number; type?: string; error?: unknown }
}

// The message of a test's error: node wraps what the test threw in an
// ERR_TEST_FAILURE whose cause it is.
export function errorMessage(error: unknown): string {
  const e = error as { cause?: unknown; message?: unknown } | null
  const inner = (e?.cause ?? e) as { message?: unknown } | null
  const message = inner !== null && typeof inner === 'object' ? inner.message : inner
  return typeof message === 'string' && message !== '' ? message : String(message ?? error)
}

export function resultOf(type: string, data: Data): Result | null {
  if (type !== 'test:pass' && type !== 'test:fail') return null
  if (data.details.type === 'suite') return null
  const status = type === 'test:fail' ? 'fail' : data.skip || data.todo ? 'skip' : 'pass'
  const r: Result = { status, name: data.name, seconds: data.details.duration_ms / 1000 }
  if (data.file !== undefined) r.file = data.file
  if (status === 'fail') r.error = errorMessage(data.details.error)
  return r
}

export default async function* reporter(source: AsyncIterable<{ type: string; data: unknown }>): AsyncGenerator<string> {
  for await (const event of source) {
    const r = resultOf(event.type, event.data as Data)
    if (r !== null) yield `${JSON.stringify(r)}\n`
  }
}
