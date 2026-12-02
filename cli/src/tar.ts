// A minimal tar writer: ustar headers, a PAX 'x' header in front of an entry
// whose path does not fit (over 100 bytes, or not ASCII), directories and
// regular files only. The server's archive/tar reads both forms.

import { createReadStream } from "node:fs";
import { lstat, readdir } from "node:fs/promises";
import { join } from "node:path";

export interface Entry {
  // The path relative to the root, with "/" between segments, no leading
  // "./" and no trailing "/".
  path: string;
  // The file on disk.
  source: string;
  dir: boolean;
  size: number;
  mtime: Date;
}

// A symlink, a socket, a device or a fifo inside the tree; the archive takes
// none of them. path is relative to the root.
export class UnsupportedEntry extends Error {
  readonly path: string;
  readonly kind: "symlink" | "special";

  constructor(path: string, kind: "symlink" | "special") {
    super(`${path} is not a regular file or a directory`);
    this.name = "UnsupportedEntry";
    this.path = path;
    this.kind = kind;
  }
}

// collect lists everything under root, parents before children, in a stable
// order, and refuses the whole tree when one entry is neither a regular file
// nor a directory. Nothing is read yet, so the refusal comes before any
// upload.
export async function collect(root: string): Promise<Entry[]> {
  const out: Entry[] = [];
  const walk = async (dir: string, rel: string) => {
    const names = (await readdir(dir)).sort();
    for (const name of names) {
      const source = join(dir, name);
      const path = rel === "" ? name : `${rel}/${name}`;
      const st = await lstat(source);
      if (st.isSymbolicLink()) throw new UnsupportedEntry(path, "symlink");
      if (st.isDirectory()) {
        out.push({ path, source, dir: true, size: 0, mtime: st.mtime });
        await walk(source, path);
      } else if (st.isFile()) {
        out.push({ path, source, dir: false, size: st.size, mtime: st.mtime });
      } else {
        throw new UnsupportedEntry(path, "special");
      }
    }
  };
  await walk(root, "");
  return out;
}

const BLOCK = 512;
// The largest size the 11 octal digits of a ustar header hold.
const MAX_OCTAL_SIZE = 0o77777777777;

function octal(value: number, width: number): string {
  // width - 1 digits and a NUL.
  return value.toString(8).padStart(width - 1, "0") + "\0";
}

function header(name: string, type: "0" | "5" | "x", size: number, mode: number, mtime: number): Buffer {
  const b = Buffer.alloc(BLOCK);
  b.write(name, 0, 100, "utf8");
  b.write(octal(mode, 8), 100, "ascii");
  b.write(octal(0, 8), 108, "ascii"); // uid
  b.write(octal(0, 8), 116, "ascii"); // gid
  b.write(octal(size > MAX_OCTAL_SIZE ? 0 : size, 12), 124, "ascii");
  b.write(octal(mtime, 12), 136, "ascii");
  b.write(" ".repeat(8), 148, "ascii"); // the checksum counts as spaces
  b.write(type, 156, "ascii");
  b.write("ustar\0", 257, "ascii");
  b.write("00", 263, "ascii");
  let sum = 0;
  for (const byte of b) sum += byte;
  b.write(sum.toString(8).padStart(6, "0") + "\0 ", 148, "ascii");
  return b;
}

// One PAX record, "<length> <key>=<value>\n", where the length counts
// itself.
function paxRecord(key: string, value: string): string {
  const rest = ` ${key}=${value}\n`;
  const restBytes = Buffer.byteLength(rest);
  let len = restBytes + 1;
  while (String(len).length + restBytes !== len) len = String(len).length + restBytes;
  return `${len}${rest}`;
}

function padding(size: number): Buffer {
  return Buffer.alloc((BLOCK - (size % BLOCK)) % BLOCK);
}

function isPlainASCII(s: string): boolean {
  return /^[\x20-\x7e]*$/.test(s);
}

// The header blocks of one entry: a PAX header first when the path or the
// size does not fit the ustar fields.
export function headerBlocks(entry: Entry): Buffer[] {
  const name = entry.dir ? `${entry.path}/` : entry.path;
  const mtime = Math.max(0, Math.floor(entry.mtime.getTime() / 1000));
  const records: string[] = [];
  if (Buffer.byteLength(name) > 100 || !isPlainASCII(name)) records.push(paxRecord("path", name));
  if (entry.size > MAX_OCTAL_SIZE) records.push(paxRecord("size", String(entry.size)));
  const blocks: Buffer[] = [];
  if (records.length > 0) {
    const data = Buffer.from(records.join(""), "utf8");
    // The ustar name of the PAX header itself is informational only.
    blocks.push(header("PaxHeader", "x", data.length, 0o644, mtime), data, padding(data.length));
  }
  // An ASCII stand-in for a name only the PAX record carries in full.
  const ustarName = records.length > 0 && !isPlainASCII(name) ? name.replace(/[^\x20-\x7e]/g, "_") : name;
  blocks.push(header(ustarName.slice(0, 100), entry.dir ? "5" : "0", entry.size, entry.dir ? 0o755 : 0o644, mtime));
  return blocks;
}

// A file whose size changed between collect() and reading it.
export class ChangedWhileReading extends Error {
  readonly path: string;

  constructor(path: string) {
    super(`${path} changed while it was being read`);
    this.name = "ChangedWhileReading";
    this.path = path;
  }
}

// tarStream yields the archive of the entries: each header, the file's
// bytes unchanged with their padding, and the two zero blocks that end it.
export async function* tarStream(entries: readonly Entry[]): AsyncGenerator<Buffer> {
  for (const entry of entries) {
    yield* headerBlocks(entry);
    if (entry.dir) continue;
    let read = 0;
    for await (const chunk of createReadStream(entry.source) as AsyncIterable<Buffer>) {
      read += chunk.length;
      if (read > entry.size) throw new ChangedWhileReading(entry.path);
      yield chunk;
    }
    if (read !== entry.size) throw new ChangedWhileReading(entry.path);
    yield padding(entry.size);
  }
  yield Buffer.alloc(BLOCK * 2);
}
