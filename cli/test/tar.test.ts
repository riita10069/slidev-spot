import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { after, test } from 'node:test'
import { tarGz } from '../src/tar.ts'

const root = mkdtempSync(join(tmpdir(), 'spot-tar-'))
after(() => rmSync(root, { recursive: true, force: true }))

function tree(files: Record<string, string>): string {
  const dir = mkdtempSync(join(root, 'tree-'))
  for (const [path, body] of Object.entries(files)) {
    mkdirSync(join(dir, path, '..'), { recursive: true })
    writeFileSync(join(dir, path), body)
  }
  return dir
}

// unpack extracts the archive with the system tar and returns its file list.
function unpack(archive: Buffer): { out: string; list: string[] } {
  const out = mkdtempSync(join(root, 'out-'))
  const file = `${out}.tgz`
  writeFileSync(file, archive)
  execFileSync('tar', ['-xzf', file, '-C', out])
  const list = execFileSync('tar', ['-tzf', file], { encoding: 'utf8' }).trim().split('\n')
  return { out, list }
}

test('packs files and directories with index.html at the root', () => {
  const dir = tree({ 'index.html': '<html>', 'assets/app.js': 'x'.repeat(1000), 'assets/modules/vue.js': '' })
  const { out, list } = unpack(tarGz(dir))
  assert.deepEqual(list, ['assets/', 'assets/app.js', 'assets/modules/', 'assets/modules/vue.js', 'index.html'])
  assert.equal(readFileSync(join(out, 'index.html'), 'utf8'), '<html>')
  assert.equal(readFileSync(join(out, 'assets/app.js'), 'utf8'), 'x'.repeat(1000))
  assert.equal(readFileSync(join(out, 'assets/modules/vue.js'), 'utf8'), '')
})

test('keeps long and non-ASCII paths whole', () => {
  const long = `${'a'.repeat(60)}/${'b'.repeat(60)}/${'c'.repeat(40)}.js`
  const dir = tree({ 'index.html': '', [long]: 'long', '画像/ロゴ.svg': 'logo' })
  const { out } = unpack(tarGz(dir))
  assert.equal(readFileSync(join(out, long), 'utf8'), 'long')
  assert.equal(readFileSync(join(out, '画像/ロゴ.svg'), 'utf8'), 'logo')
})

test('refuses a symbolic link', () => {
  const dir = tree({ 'index.html': '' })
  symlinkSync('/etc/passwd', join(dir, 'passwd'))
  assert.throws(() => tarGz(dir), /passwd .* is not a plain file or directory/)
})
