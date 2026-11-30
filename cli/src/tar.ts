// A gzip-compressed tar of a directory, as POST /api/decks takes for `dist`:
// plain files and directories only, paths relative to the directory, so its
// index.html is at the root of the archive.
import { lstatSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

const BLOCK = 512

// tarGz returns the archive of every file and directory under dir, in a stable
// (sorted) order. A symbolic link or a special file is an error: the server
// refuses archives with them, and following a link could pack a file from
// outside dir.
export function tarGz(dir: string): Buffer {
  const blocks: Buffer[] = []
  walk(dir, '', blocks)
  blocks.push(Buffer.alloc(BLOCK * 2))
  return gzipSync(Buffer.concat(blocks))
}

function walk(root: string, rel: string, blocks: Buffer[]): void {
  for (const name of readdirSync(join(root, rel)).sort()) {
    const path = rel === '' ? name : `${rel}/${name}`
    const st = lstatSync(join(root, path))
    if (st.isDirectory()) {
      blocks.push(...entry(`${path}/`, '5', 0o755, 0, st.mtime))
      walk(root, path, blocks)
    } else if (st.isFile()) {
      const body = readFileSync(join(root, path))
      blocks.push(...entry(path, '0', 0o644, body.length, st.mtime), body, padding(body.length))
    } else {
      throw new Error(`${path} in ${root} is not a plain file or directory`)
    }
  }
}

// entry is the header of one member. A path that does not fit the ustar name
// field goes before it in a PAX extended header, which also keeps paths that
// are not ASCII intact.
function entry(path: string, type: string, mode: number, size: number, mtime: Date): Buffer[] {
  const name = Buffer.from(path)
  if (name.length <= 100) return [header(name, type, mode, size, mtime)]
  const record = paxRecord('path', path)
  return [
    header(Buffer.from('PaxHeader'), 'x', 0o644, record.length, mtime),
    record,
    padding(record.length),
    header(name.subarray(0, 100), type, mode, size, mtime),
  ]
}

// paxRecord is "<length> <key>=<value>\n", where length counts itself.
function paxRecord(key: string, value: string): Buffer {
  const rest = ` ${key}=${value}\n`
  const restLen = Buffer.byteLength(rest)
  let len = restLen + 1
  while (String(len).length + restLen !== len) len++
  return Buffer.from(`${len}${rest}`)
}

function header(name: Buffer, type: string, mode: number, size: number, mtime: Date): Buffer {
  const h = Buffer.alloc(BLOCK)
  name.copy(h, 0, 0, Math.min(name.length, 100))
  octal(h, 100, 8, mode)
  octal(h, 108, 8, 0) // uid
  octal(h, 116, 8, 0) // gid
  octal(h, 124, 12, size)
  octal(h, 136, 12, Math.max(0, Math.floor(mtime.getTime() / 1000)))
  h.write('        ', 148, 'ascii') // the checksum counts its own field as spaces
  h.write(type, 156, 'ascii')
  h.write('ustar\u000000', 257, 'ascii')
  let sum = 0
  for (const b of h) sum += b
  h.write(`${sum.toString(8).padStart(6, '0')}\u0000 `, 148, 'ascii')
  return h
}

function octal(h: Buffer, at: number, width: number, n: number): void {
  h.write(`${n.toString(8).padStart(width - 1, '0')}\u0000`, at, 'ascii')
}

function padding(len: number): Buffer {
  return Buffer.alloc((BLOCK - (len % BLOCK)) % BLOCK)
}
