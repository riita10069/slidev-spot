import assert from 'node:assert/strict'
import { test } from 'node:test'

import { chunks, mux, parse, still, totalMs } from './readme-assets/animated-webp.ts'

// Two real 1x1 WebP files: a lossy one (one VP8 chunk of 22 bytes) and a
// lossless one with alpha (one VP8L chunk of 13 bytes, an odd size).
const lossy = Buffer.from('UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA', 'base64')
const lossless = Buffer.from('UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==', 'base64')

function riff(...parts: [string, Buffer][]): Buffer {
  const body = Buffer.concat([
    Buffer.from('WEBP'),
    ...parts.map(([fourcc, data]) => {
      const head = Buffer.alloc(8)
      head.write(fourcc, 0, 'latin1')
      head.writeUInt32LE(data.length, 4)
      return Buffer.concat([head, data, Buffer.alloc(data.length % 2)])
    }),
  ])
  const head = Buffer.alloc(8)
  head.write('RIFF')
  head.writeUInt32LE(body.length, 4)
  return Buffer.concat([head, body])
}

// The lossy still as Chrome writes it: VP8X (the ICC flag, a 1x1 canvas),
// an ICCP colour profile, then the bitstream.
function asChrome(webp: Buffer): Buffer {
  const vp8x = Buffer.alloc(10)
  vp8x[0] = 0x20
  return riff(['VP8X', vp8x], ['ICCP', Buffer.alloc(456, 7)], ...chunks(webp).map((c): [string, Buffer] => [c.fourcc, c.data]))
}

test('chunks reads a RIFF WEBP file and checks every size', () => {
  assert.deepEqual(
    chunks(lossy).map((c) => [c.fourcc, c.data.length]),
    [['VP8 ', 22]],
  )
  assert.throws(() => chunks(Buffer.from('RIFF\0\0\0\0WAVE')), /not a RIFF WEBP/)
  assert.throws(() => chunks(lossy.subarray(0, 30)), /RIFF size is 34/)
  const cut = Buffer.from(lossy)
  cut.writeUInt32LE(30, 16)
  assert.throws(() => chunks(cut), /VP8  chunk says 30 bytes/)
})

test('still takes the image chunks of a still, dropping VP8X and ICCP', () => {
  const s = still(asChrome(lossy))
  assert.deepEqual([s.width, s.height, s.alpha], [1, 1, false])
  assert.deepEqual(
    s.frame.map((c) => c.fourcc),
    ['VP8 '],
  )
  assert.equal(still(lossless).alpha, true)
  const wide = Buffer.alloc(10)
  wide.writeUIntLE(9, 4, 3)
  assert.throws(() => still(riff(['VP8X', wide], ...chunks(lossy).map((c): [string, Buffer] => [c.fourcc, c.data]))), /canvas is 10x1, the image 1x1/)
  assert.throws(() => still(riff(['ICCP', Buffer.alloc(4)])), /one VP8 or VP8L chunk, this one 0/)
  assert.throws(() => still(mux([{ webp: lossy, durationMs: 10 }])), /already an animation/)
})

test('mux wraps the stills in VP8X, ANIM and one ANMF per frame, and parse reads them back', () => {
  const out = mux([
    { webp: lossy, durationMs: 100 },
    { webp: asChrome(lossy), durationMs: 250 },
    { webp: lossy, durationMs: 1000 },
  ])
  assert.equal(out.readUInt32LE(4), out.length - 8, 'the RIFF size')
  const a = parse(out)
  assert.deepEqual([a.width, a.height, a.alpha, a.loops], [1, 1, false, 0])
  assert.deepEqual(a.background, [255, 255, 255, 255])
  // VP8X 10 bytes, ANIM 6, each ANMF its 16-byte header and the 8-byte
  // header and 22 bytes of the VP8 chunk: no ICCP in the second.
  assert.deepEqual(a.chunks, [
    { fourcc: 'VP8X', size: 10 },
    { fourcc: 'ANIM', size: 6 },
    { fourcc: 'ANMF', size: 46 },
    { fourcc: 'ANMF', size: 46 },
    { fourcc: 'ANMF', size: 46 },
  ])
  assert.equal(out.length, 12 + 18 + 14 + 3 * 54)
  assert.deepEqual(
    a.frames.map((f) => f.durationMs),
    [100, 250, 1000],
  )
  assert.equal(totalMs(a), 1350)
  for (const f of a.frames) {
    assert.deepEqual(f, { x: 0, y: 0, width: 1, height: 1, durationMs: f.durationMs, blend: false, dispose: false, chunks: [{ fourcc: 'VP8 ', size: 22 }] })
  }
  assert.equal(out[20], 0x02, 'VP8X flags: animation only')
})

test('mux pads odd chunks and flags alpha, and keeps the loop count and background', () => {
  const out = mux([{ webp: lossless, durationMs: 40 }, { webp: lossless, durationMs: 0xffffff }], { loops: 3, background: [1, 2, 3, 4] })
  const a = parse(out)
  assert.equal(a.alpha, true)
  assert.equal(a.loops, 3)
  assert.deepEqual(a.background, [1, 2, 3, 4])
  // 16 + 8 + 13 and one byte of padding.
  assert.deepEqual(
    a.chunks.slice(2).map((c) => c.size),
    [38, 38],
  )
  assert.deepEqual(
    a.frames.map((f) => f.chunks),
    [[{ fourcc: 'VP8L', size: 13 }], [{ fourcc: 'VP8L', size: 13 }]],
  )
  assert.equal(totalMs(a), 40 + 0xffffff)
})

test('mux refuses no frames, frames of another size and durations out of range', () => {
  assert.throws(() => mux([]), /at least one frame/)
  const two = Buffer.from(lossless)
  // The VP8L header after the signature: width-1 in the low 14 bits.
  two.writeUInt32LE(two.readUInt32LE(21) | 1, 21)
  assert.equal(still(two).width, 2)
  assert.throws(() => mux([{ webp: lossless, durationMs: 10 }, { webp: two, durationMs: 10 }]), /frame 1 is 2x1, not 1x1/)
  for (const durationMs of [0, 1.5, 0x1000000, -1]) {
    assert.throws(() => mux([{ webp: lossy, durationMs }]), /a whole number from 1 to 16777215/, String(durationMs))
  }
})

test('parse refuses a still and a frame outside the canvas', () => {
  assert.throws(() => parse(lossy), /starts with a 10-byte VP8X/)
  assert.throws(() => parse(asChrome(lossy)), /no animation flag/)
  const out = mux([{ webp: lossy, durationMs: 10 }])
  // The ANMF's x offset, in units of two pixels.
  out.writeUIntLE(1, 12 + 18 + 14 + 8, 3)
  assert.throws(() => parse(out), /ANMF 0 reaches outside the 1x1 canvas/)
})
