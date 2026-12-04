import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { test, type TestContext } from 'node:test'
import { fileURLToPath } from 'node:url'

import {
  cliReads,
  collect,
  type Implicit,
  implicitProblems,
  parseTable,
  problems,
  type Readme,
  readmes,
  repoRoot,
  serverReads,
  tableProblems,
} from './env-table.ts'

const script = fileURLToPath(new URL('./env-table.ts', import.meta.url))

// A repository of the given files (path -> content), removed after the test.
function fixture(t: TestContext, files: Record<string, string>): string {
  const root = mkdtempSync(join(tmpdir(), 'env-table-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true })
    writeFileSync(join(root, path), content)
  }
  return root
}

const sources = {
  'cmd/app/main.go': 'func main() { cfg := load(os.Getenv); _ = getenv("APP_HOME") }\n',
  'internal/config/config.go': [
    'port, err := parsePort(getenv, "PORT", 3000)',
    'url := orDefault(getenv("PUBLIC_URL"), "x")',
    'func parsePort(getenv func(string) string, name string, def int) (int, error) {',
    '',
  ].join('\n'),
  'internal/config/config_test.go': 'getenv("ONLY_IN_A_TEST")\n',
  'internal/store/pg/pg_integration_test.go': 'getenv("ONLY_IN_AN_INTEGRATION_TEST")\n',
  'cli/src/run.ts': 'const url = env.SLIDEV_SPOT_URL ?? io.env.SPOT_TOKEN;\nconst lower = env.notAVariable;\n',
  'cli/src/run.test.ts': 'env.ONLY_IN_A_CLI_TEST\n',
  'cli/src/tmp.ts': 'mkdtemp(join(tmpdir(), "x-"))\n',
}

const fixtureImplicit: Implicit[] = [
  { names: ['TMPDIR'], reader: 'CLI', file: 'cli/src/tmp.ts', code: 'mkdtemp(join(tmpdir(),' },
  { names: ['TMPDIR'], reader: 'server', file: 'internal/config/config.go', code: 'parsePort(getenv' },
]

const fixtureReadme: Readme = { path: 'README.md', heading: '## Configuration', columns: ['Variable', 'Read by', 'Purpose', 'Default', 'Required'] }

const goodTable = [
  '# App',
  '',
  '## Configuration',
  '',
  'Some words.',
  '',
  '| Variable | Read by | Purpose | Default | Required |',
  '|---|---|---|---|---|',
  '| `APP_HOME` | server | Home. | `.` | no |',
  '| `PORT` | server | Port, as in `a \\| b`. | `3000` | no |',
  '| `PUBLIC_URL` | server | URL. | `http://localhost:$PORT` | no |',
  '| `SLIDEV_SPOT_URL` | CLI | Server. | none | yes |',
  '| `SPOT_TOKEN` | CLI | Token. | none | yes |',
  '| `TMPDIR` | server and CLI | Temporary files. | `/tmp` | no |',
  '',
  '## Next',
  '',
  '| Variable | Read by | Purpose | Default | Required |',
  '|---|---|---|---|---|',
  '| `UNRELATED` | server | Not in the configuration table. | none | no |',
  '',
].join('\n')

test('serverReads finds getenv and parsePort calls, and only those', () => {
  assert.deepEqual(serverReads(sources['internal/config/config.go']), ['PUBLIC_URL', 'PORT'])
  assert.deepEqual(serverReads('os.Getenv("X"); getenv(name); lookup("Y")'), [])
})

test('cliReads finds env.NAME and io.env.NAME, not lowercase properties', () => {
  assert.deepEqual(cliReads(sources['cli/src/run.ts']), ['SLIDEV_SPOT_URL', 'SPOT_TOKEN'])
  assert.deepEqual(cliReads('const [a, b] = [env.LC_ALL, process.env.LANG]'), ['LC_ALL', 'LANG'])
})

test('collect reads non-test sources only and adds the implicit reads', (t) => {
  const root = fixture(t, sources)
  const reads = collect(root, fixtureImplicit)
  assert.deepEqual([...reads.keys()].sort(), ['APP_HOME', 'PORT', 'PUBLIC_URL', 'SLIDEV_SPOT_URL', 'SPOT_TOKEN', 'TMPDIR'])
  assert.deepEqual([...reads.get('TMPDIR')!.readers].sort(), ['CLI', 'server'])
  assert.deepEqual([...reads.get('PORT')!.files], ['internal/config/config.go'])
  assert.deepEqual([...reads.get('SLIDEV_SPOT_URL')!.readers], ['CLI'])
})

test('implicitProblems names the entry whose code is gone, or whose absent code appeared', (t) => {
  const root = fixture(t, sources)
  assert.deepEqual(implicitProblems(root, fixtureImplicit), [])
  const found = implicitProblems(root, [
    { names: ['TMP', 'TEMP'], reader: 'CLI', file: 'cli/src/tmp.ts', code: 'os.tmpdir()' },
    { names: ['HTTPS_PROXY'], reader: 'server', file: 'cmd/app/main.go', code: 'func main()', absent: 'os.Getenv' },
    { names: ['HOME'], reader: 'server', file: 'cmd/gone.go', code: 'x' },
  ])
  assert.equal(found.length, 3)
  assert.match(found[0]!, /cli\/src\/tmp\.ts no longer has "os\.tmpdir\(\)".*CLI read TMP, TEMP/)
  assert.match(found[1]!, /cmd\/app\/main\.go now has "os\.Getenv".*HTTPS_PROXY/)
  assert.match(found[2]!, /cmd\/gone\.go is gone.*HOME/)
})

test('parseTable takes the table under the heading, with escaped pipes inside cells', () => {
  const table = parseTable(goodTable, '## Configuration')!
  assert.deepEqual(table.header, ['Variable', 'Read by', 'Purpose', 'Default', 'Required'])
  assert.equal(table.rows.length, 6)
  assert.deepEqual(table.rows[1]!.cells, ['`PORT`', 'server', 'Port, as in `a \\| b`.', '`3000`', 'no'])
  assert.equal(table.rows[0]!.line, 9)
  assert.equal(parseTable(goodTable, '## Missing'), undefined)
  assert.equal(parseTable('## Configuration\n\nNo table.\n\n## Next\n\n| a |\n|---|\n| b |\n', '## Configuration'), undefined)
})

test('a table that matches the code has no problems', (t) => {
  const root = fixture(t, { ...sources, 'README.md': goodTable })
  assert.deepEqual(problems(root, [fixtureReadme], fixtureImplicit), [])
})

test('tableProblems names the missing, extra, repeated and incomplete rows', (t) => {
  const root = fixture(t, sources)
  const reads = collect(root, fixtureImplicit)
  const bad = goodTable
    .replace('| `PUBLIC_URL` | server | URL. | `http://localhost:$PORT` | no |\n', '')
    .replace('| `SPOT_TOKEN` | CLI | Token. | none | yes |', '| `SPOT_TOKEN` | CLI | Token. | none |')
    .replace('| `APP_HOME` | server | Home. | `.` | no |', '| `APP_HOME` | server | Home. |  | no |\n| `NOT_READ` | server | Extra. | none | no |')
    .replace('| `TMPDIR` | server and CLI |', '| `TMPDIR` | CLI |')
    .replace('| `SLIDEV_SPOT_URL` | CLI | Server. | none | yes |', '| `SLIDEV_SPOT_URL` | CLI | Server. | none | yes |\n| `PORT` | server | Again. | `3000` | no |')
  const found = tableProblems(fixtureReadme, bad, reads)
  const expect = [
    /README\.md:9: APP_HOME has no Default/,
    /README\.md:10: NOT_READ is in the table, but neither the server nor the CLI reads it/,
    /README\.md:13: PORT has a second row/,
    /README\.md:14: SPOT_TOKEN has 4 columns, not 5/,
    /README\.md:15: TMPDIR is read by server and CLI, but its row says CLI/,
    /README\.md, ## Configuration: PUBLIC_URL has no row \(read by the server in internal\/config\/config\.go\)/,
  ]
  assert.equal(found.length, expect.length, found.join('\n'))
  expect.forEach((re, i) => assert.match(found[i]!, re))
})

test('tableProblems reports a missing table and wrong columns', (t) => {
  const reads = collect(fixture(t, sources), fixtureImplicit)
  assert.deepEqual(tableProblems(fixtureReadme, '# App\n', reads), ['README.md, ## Configuration: no table under the heading'])
  const renamed = goodTable.replace('| Variable | Read by | Purpose | Default | Required |', '| Variable | Purpose | Default |')
  assert.match(tableProblems(fixtureReadme, renamed, reads)[0]!, /the columns are Variable \| Purpose \| Default, not Variable \| Read by/)
})

test('a README in the list that does not exist is a problem', (t) => {
  const root = fixture(t, sources)
  assert.deepEqual(problems(root, [fixtureReadme], fixtureImplicit), ['README.md is missing'])
})

test('a Japanese table is read by its own heading and columns, with server と CLI as both readers', (t) => {
  const root = fixture(t, sources)
  const reads = collect(root, fixtureImplicit)
  const ja: Readme = { path: 'README.ja.md', heading: '## 設定', columns: ['変数', '読むもの', '用途', '既定', '必須'] }
  const table = goodTable
    .replace('## Configuration', '## 設定')
    .replace('| Variable | Read by | Purpose | Default | Required |', '| 変数 | 読むもの | 用途 | 既定 | 必須 |')
    .replace('server and CLI', 'server と CLI')
  assert.deepEqual(tableProblems(ja, table, reads), [])
  assert.deepEqual(tableProblems(ja, table.replace('server と CLI', 'CLI'), reads), [
    'README.ja.md:14: TMPDIR is read by server and CLI, but its row says CLI',
  ])
})

test('the READMEs of this repository document every variable the code reads', () => {
  assert.deepEqual(readmes.map((r) => r.path), ['README.md', 'README.ja.md'])
  assert.deepEqual(problems(repoRoot), [])
  // The scan itself still finds the known reads, so an empty result above is
  // not an empty scan.
  const reads = collect(repoRoot)
  for (const name of ['PORT', 'DECKS_PORT', 'DATA_DIR', 'DATABASE_URL', 'ADMIN_PASSWORD', 'OIDC_CLIENT_SECRET', 'S3_REGION']) {
    assert.deepEqual([...reads.get(name)!.readers], ['server'], name)
  }
  for (const name of ['SLIDEV_SPOT_URL', 'SLIDEV_SPOT_TOKEN', 'LC_ALL', 'LC_MESSAGES', 'LANG', 'TMP', 'TEMP']) {
    assert.deepEqual([...reads.get(name)!.readers], ['CLI'], name)
  }
})

test('node env-table.ts prints the problems and exits 1, or exits 0', (t) => {
  const bad = fixture(t, { ...sources, 'README.md': '# App\n' })
  const failed = spawnSync(process.execPath, [script, bad], { encoding: 'utf8' })
  assert.equal(failed.status, 1)
  assert.match(failed.stdout, /README\.md, ## Configuration: no table under the heading/)
  const passed = spawnSync(process.execPath, [script], { encoding: 'utf8' })
  assert.equal(passed.status, 0, passed.stdout + passed.stderr)
  assert.equal(passed.stdout, '')
})
