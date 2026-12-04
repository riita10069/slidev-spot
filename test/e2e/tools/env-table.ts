// The configuration table of the READMEs, checked against the code: every
// environment variable the server or the CLI reads has a row, and every row
// names a variable one of them reads. Run by node with type stripping,
// without dependencies:
//
//   node env-table.ts [root]   prints what is wrong with the tables of the
//                              repository at [root] (default: this one) and
//                              exits 1, or prints nothing and exits 0
//
// What counts as a read:
//   server  getenv("NAME") and parsePort(getenv, "NAME" in the Go source of
//           cmd/ and internal/ (not *_test.go files);
//   CLI     env.NAME and io.env.NAME in cli/src (not *.test.ts files);
//   both    the variables in `implicit` below: read by a library or the
//           runtime because of a call in our code, which must still be there.
// Variables every Go or Node program reads (GODEBUG, GOMAXPROCS,
// NODE_OPTIONS, ...) are not ours to document and are not listed. Neither are
// the variables the CLI only passes on to `slidev build` (its whole
// environment but SLIDEV_SPOT_TOKEN).
import { readdirSync, readFileSync, realpathSync } from 'node:fs'
import { join, relative, sep } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

export type Reader = 'server' | 'CLI'

// A README with a configuration table: the heading the table follows and its
// columns, in order. The first column holds the variable, the second who
// reads it: a cell that has the word "server", "CLI" or both.
export interface Readme {
  path: string
  heading: string
  columns: string[]
}

export const readmes: Readme[] = [
  {
    path: 'README.md',
    heading: '## Configuration',
    columns: ['Variable', 'Read by', 'Purpose', 'Default', 'Required'],
  },
  {
    path: 'README.ja.md',
    heading: '## 設定',
    columns: ['変数', '読むもの', '用途', '既定', '必須'],
  },
]

// Variables read without a getenv or env.NAME in our code. code is a piece of
// file that makes the read happen; problems() fails when it is gone, so that
// the entry goes too (or is tied to the new code). absent, when given, must
// not be in file: its presence would stop the read.
export interface Implicit {
  names: string[]
  reader: Reader
  file: string
  code: string
  absent?: string
}

export const implicit: Implicit[] = [
  // The OIDC client has no Transport, so it uses http.DefaultTransport:
  // Proxy is http.ProxyFromEnvironment (HTTPS_PROXY, HTTP_PROXY, NO_PROXY and
  // their lowercase forms), and crypto/x509 loads the system roots from
  // SSL_CERT_FILE / SSL_CERT_DIR when they are set.
  {
    names: ['HTTPS_PROXY', 'HTTP_PROXY', 'NO_PROXY', 'SSL_CERT_FILE', 'SSL_CERT_DIR'],
    reader: 'server',
    file: 'internal/oidc/provider.go',
    code: '&http.Client{Timeout: httpTimeout}',
  },
  // minio-go v7 without a Transport in its Options uses its DefaultTransport:
  // http.ProxyFromEnvironment, and the system roots (SSL_CERT_FILE,
  // SSL_CERT_DIR) with SSL_CERT_FILE also added on top.
  {
    names: ['HTTPS_PROXY', 'HTTP_PROXY', 'NO_PROXY', 'SSL_CERT_FILE', 'SSL_CERT_DIR'],
    reader: 'server',
    file: 'internal/store/s3/s3.go',
    code: 'minio.New(',
    absent: 'Transport:',
  },
  // pgx's ParseConfig reads the PG* variables (PGHOST, PGPASSWORD,
  // PGSSLMODE, ... 25 of them) under the connection string's settings, and
  // HOME for ~/.pgpass, ~/.pg_service.conf and ~/.postgresql/*; a TLS
  // connection checked against the system roots reads SSL_CERT_FILE and
  // SSL_CERT_DIR.
  {
    names: ['PG*', 'HOME', 'SSL_CERT_FILE', 'SSL_CERT_DIR'],
    reader: 'server',
    file: 'internal/store/postgres/postgres.go',
    code: 'pgx.ParseConfig(connString)',
  },
  // SQLite (modernc.org/sqlite) puts its temporary files in SQLITE_TMPDIR,
  // else TMPDIR, else the first writable of /var/tmp, /usr/tmp, /tmp and the
  // current directory.
  {
    names: ['SQLITE_TMPDIR', 'TMPDIR'],
    reader: 'server',
    file: 'internal/store/sqlite/sqlite.go',
    code: '_ "modernc.org/sqlite"',
  },
  // The CLI's fetch (undici) takes HTTPS_PROXY, HTTP_PROXY and NO_PROXY
  // when Node runs with NODE_USE_ENV_PROXY=1.
  {
    names: ['HTTPS_PROXY', 'HTTP_PROXY', 'NO_PROXY'],
    reader: 'CLI',
    file: 'cli/src/api.ts',
    code: 'await fetch(endpoint',
  },
  // The CLI packs the SPA in os.tmpdir(): TMPDIR, else TMP, else TEMP, else
  // /tmp.
  {
    names: ['TMPDIR', 'TMP', 'TEMP'],
    reader: 'CLI',
    file: 'cli/src/publish.ts',
    code: 'mkdtemp(join(tmpdir(), "slidev-spot-"))',
  },
]

const serverPatterns = [/\bgetenv\("([A-Z][A-Z0-9_]*)"\)/g, /\bparsePort\(getenv, "([A-Z][A-Z0-9_]*)"/g]
const cliPatterns = [/\benv\.([A-Z][A-Z0-9_]*)\b/g]

function matches(source: string, patterns: RegExp[]): string[] {
  return patterns.flatMap((p) => [...source.matchAll(p)].map((m) => m[1] ?? ''))
}

export function serverReads(source: string): string[] {
  return matches(source, serverPatterns)
}

export function cliReads(source: string): string[] {
  return matches(source, cliPatterns)
}

// The non-test source files under dir (relative to root), with / separators.
function sources(root: string, dir: string, ext: string, test: string): string[] {
  let entries
  try {
    entries = readdirSync(join(root, dir), { recursive: true, withFileTypes: true })
  } catch {
    return []
  }
  return entries
    .filter((e) => e.isFile() && e.name.endsWith(ext) && !e.name.endsWith(test))
    .map((e) => relative(root, join(e.parentPath, e.name)).split(sep).join('/'))
    .sort()
}

export interface Read {
  readers: Set<Reader>
  files: Set<string>
}

// Every variable read under root, with who reads it and where.
export function collect(root: string, implicitReads: Implicit[] = implicit): Map<string, Read> {
  const reads = new Map<string, Read>()
  const add = (name: string, reader: Reader, file: string) => {
    const read = reads.get(name) ?? { readers: new Set(), files: new Set() }
    read.readers.add(reader)
    read.files.add(file)
    reads.set(name, read)
  }
  const scan = (files: string[], reader: Reader, read: (source: string) => string[]) => {
    for (const file of files) {
      for (const name of read(readFileSync(join(root, file), 'utf8'))) add(name, reader, file)
    }
  }
  scan([...sources(root, 'cmd', '.go', '_test.go'), ...sources(root, 'internal', '.go', '_test.go')], 'server', serverReads)
  scan(sources(root, 'cli/src', '.ts', '.test.ts'), 'CLI', cliReads)
  for (const i of implicitReads) {
    for (const name of i.names) add(name, i.reader, i.file)
  }
  return reads
}

// What is wrong with the implicit entries: code that is no longer in its
// file, or absent code that now is.
export function implicitProblems(root: string, implicitReads: Implicit[] = implicit): string[] {
  const problems: string[] = []
  for (const i of implicitReads) {
    const names = i.names.join(', ')
    let source: string
    try {
      source = readFileSync(join(root, i.file), 'utf8')
    } catch {
      problems.push(`${i.file} is gone, but env-table.ts says it makes the ${i.reader} read ${names}`)
      continue
    }
    if (!source.includes(i.code)) {
      problems.push(`${i.file} no longer has ${JSON.stringify(i.code)}, which env-table.ts says makes the ${i.reader} read ${names}`)
    }
    if (i.absent !== undefined && source.includes(i.absent)) {
      problems.push(`${i.file} now has ${JSON.stringify(i.absent)}, which may stop the ${i.reader} reading ${names}: check and update env-table.ts`)
    }
  }
  return problems
}

export interface Row {
  line: number
  cells: string[]
}

export interface Table {
  header: string[]
  rows: Row[]
}

function cellsOf(line: string): string[] {
  let s = line.trim()
  if (s.startsWith('|')) s = s.slice(1)
  if (s.endsWith('|') && !s.endsWith('\\|')) s = s.slice(0, -1)
  // A \| is a pipe inside a cell.
  return s.split(/(?<!\\)\|/).map((c) => c.trim())
}

// The first table after the line that is exactly heading, before the next
// heading; undefined when there is no such heading or table.
export function parseTable(markdown: string, heading: string): Table | undefined {
  const lines = markdown.split('\n')
  const start = lines.findIndex((l) => l.trimEnd() === heading)
  if (start < 0) return undefined
  let i = start + 1
  while (i < lines.length && !lines[i]!.trimStart().startsWith('|')) {
    if (/^#{1,6} /.test(lines[i]!)) return undefined
    i++
  }
  if (i + 1 >= lines.length) return undefined
  const header = cellsOf(lines[i]!)
  if (!/^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test(lines[i + 1]!)) return undefined
  const rows: Row[] = []
  for (let j = i + 2; j < lines.length && lines[j]!.trimStart().startsWith('|'); j++) {
    rows.push({ line: j + 1, cells: cellsOf(lines[j]!) })
  }
  return { header, rows }
}

// The variable a first cell names: `NAME`, with or without the backticks.
function variableOf(cell: string): string {
  return cell.replace(/^`(.*)`$/, '$1').trim()
}

function readersOf(cell: string): Set<Reader> {
  const readers = new Set<Reader>()
  if (/\bserver\b/.test(cell)) readers.add('server')
  if (/\bCLI\b/.test(cell)) readers.add('CLI')
  return readers
}

const describe = (readers: Set<Reader>) => (readers.size === 0 ? 'nobody' : [...readers].sort().reverse().join(' and '))

// What is wrong with readme's table against reads.
export function tableProblems(readme: Readme, markdown: string, reads: Map<string, Read>): string[] {
  const at = `${readme.path}, ${readme.heading}`
  const table = parseTable(markdown, readme.heading)
  if (table === undefined) return [`${at}: no table under the heading`]
  const problems: string[] = []
  if (table.header.join(' | ') !== readme.columns.join(' | ')) {
    problems.push(`${at}: the columns are ${table.header.join(' | ')}, not ${readme.columns.join(' | ')}`)
  }
  const seen = new Set<string>()
  for (const row of table.rows) {
    const name = variableOf(row.cells[0] ?? '')
    const where = `${readme.path}:${row.line}`
    if (name === '') {
      problems.push(`${where}: a row without a variable`)
      continue
    }
    if (seen.has(name)) problems.push(`${where}: ${name} has a second row`)
    seen.add(name)
    if (row.cells.length !== readme.columns.length) {
      problems.push(`${where}: ${name} has ${row.cells.length} columns, not ${readme.columns.length}`)
    }
    readme.columns.forEach((column, k) => {
      if (k < row.cells.length && row.cells[k] === '') problems.push(`${where}: ${name} has no ${column}`)
    })
    const read = reads.get(name)
    if (read === undefined) {
      problems.push(`${where}: ${name} is in the table, but neither the server nor the CLI reads it`)
      continue
    }
    const said = readersOf(row.cells[1] ?? '')
    if (row.cells[1] && describe(said) !== describe(read.readers)) {
      problems.push(`${where}: ${name} is read by ${describe(read.readers)}, but its row says ${describe(said)}`)
    }
  }
  for (const [name, read] of [...reads].sort(([a], [b]) => a.localeCompare(b))) {
    if (!seen.has(name)) {
      problems.push(`${at}: ${name} has no row (read by the ${describe(read.readers)} in ${[...read.files].join(', ')})`)
    }
  }
  return problems
}

// Everything wrong with the repository at root.
export function problems(root: string, readmeList: Readme[] = readmes, implicitReads: Implicit[] = implicit): string[] {
  const reads = collect(root, implicitReads)
  const found = implicitProblems(root, implicitReads)
  for (const readme of readmeList) {
    let markdown: string
    try {
      markdown = readFileSync(join(root, readme.path), 'utf8')
    } catch {
      found.push(`${readme.path} is missing`)
      continue
    }
    found.push(...tableProblems(readme, markdown, reads))
  }
  return found
}

export const repoRoot = fileURLToPath(new URL('../../..', import.meta.url))

if (process.argv[1] !== undefined && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  const found = problems(process.argv[2] ?? repoRoot)
  for (const p of found) console.log(p)
  process.exit(found.length === 0 ? 0 : 1)
}
