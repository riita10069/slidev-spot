// A small animated-WebP muxer for the README's demo: it wraps still WebP
// files, as Chrome encodes them (canvas.toDataURL('image/webp')), into one
// animation, and parses an animation back for the checks. Pure, so
// tools/readme-assets-webp.test.ts checks it without a browser.
//
// The container (https://developers.google.com/speed/webp/docs/riff_container):
// RIFF <size> WEBP, then a VP8X chunk with the animation flag and the canvas
// size, an ANIM chunk (background colour, loop count), and one ANMF chunk per
// frame: its offset, size, duration and blending, followed by the frame's
// own ALPH (optional) and VP8 or VP8L chunks. A still's VP8X and ICCP (the
// colour profile Chrome adds) do not belong in a frame and are dropped.

export interface Chunk {
  fourcc: string
  data: Buffer
}

// The chunks of a RIFF WEBP file, or of a run of chunks (an ANMF's frame
// data) with riff false. Every size is checked against the bytes there are.
export function chunks(bytes: Buffer, riff = true): Chunk[] {
  let body = bytes
  if (riff) {
    if (bytes.length < 12 || bytes.toString('latin1', 0, 4) !== 'RIFF' || bytes.toString('latin1', 8, 12) !== 'WEBP') {
      throw new Error('not a RIFF WEBP file')
    }
    const size = bytes.readUInt32LE(4)
    if (size + 8 !== bytes.length) throw new Error(`the RIFF size is ${size}, but the file has ${bytes.length - 8} bytes after it`)
    body = bytes.subarray(12)
  }
  const out: Chunk[] = []
  let at = 0
  while (at < body.length) {
    if (at + 8 > body.length) throw new Error(`a chunk header at byte ${at} is cut off`)
    const fourcc = body.toString('latin1', at, at + 4)
    const size = body.readUInt32LE(at + 4)
    const end = at + 8 + size
    if (end > body.length) throw new Error(`the ${fourcc} chunk says ${size} bytes, more than there are`)
    out.push({ fourcc, data: body.subarray(at + 8, end) })
    // A chunk of an odd size is followed by one padding byte.
    at = end + (size % 2)
  }
  return out
}

function chunk(fourcc: string, data: Buffer): Buffer {
  const head = Buffer.alloc(8)
  head.write(fourcc, 0, 'latin1')
  head.writeUInt32LE(data.length, 4)
  return Buffer.concat([head, data, Buffer.alloc(data.length % 2)])
}

// The size of a VP8 (lossy) or VP8L (lossless) bitstream, read from its
// header, and whether a VP8L one has alpha.
function bitstreamSize(c: Chunk): { width: number; height: number; alpha: boolean } {
  if (c.fourcc === 'VP8 ') {
    if (c.data.length < 10 || c.data[3] !== 0x9d || c.data[4] !== 0x01 || c.data[5] !== 0x2a) throw new Error('a VP8 chunk without the VP8 start code')
    return { width: c.data.readUInt16LE(6) & 0x3fff, height: c.data.readUInt16LE(8) & 0x3fff, alpha: false }
  }
  if (c.data.length < 5 || c.data[0] !== 0x2f) throw new Error('a VP8L chunk without the VP8L signature')
  const bits = c.data.readUInt32LE(1)
  return { width: (bits & 0x3fff) + 1, height: ((bits >>> 14) & 0x3fff) + 1, alpha: ((bits >>> 28) & 1) === 1 }
}

export interface Still {
  width: number
  height: number
  alpha: boolean
  // The chunks a frame carries: ALPH (when there is one) and the bitstream.
  frame: Chunk[]
}

// One still WebP file taken apart: its size and the chunks of its image.
export function still(webp: Buffer): Still {
  const all = chunks(webp)
  const vp8x = all.find((c) => c.fourcc === 'VP8X')
  if (vp8x !== undefined && (vp8x.data[0] ?? 0) & 0x02) throw new Error('the WebP is already an animation')
  const bitstream = all.filter((c) => c.fourcc === 'VP8 ' || c.fourcc === 'VP8L')
  const image = bitstream[0]
  if (bitstream.length !== 1 || image === undefined) throw new Error(`a still WebP has one VP8 or VP8L chunk, this one ${bitstream.length}`)
  const alph = all.filter((c) => c.fourcc === 'ALPH')
  if (alph.length > 0 && image.fourcc !== 'VP8 ') throw new Error('an ALPH chunk goes with a VP8 bitstream only')
  const size = bitstreamSize(image)
  if (vp8x !== undefined) {
    const width = vp8x.data.readUIntLE(4, 3) + 1
    const height = vp8x.data.readUIntLE(7, 3) + 1
    if (width !== size.width || height !== size.height) throw new Error(`the VP8X canvas is ${width}x${height}, the image ${size.width}x${size.height}`)
  }
  return { width: size.width, height: size.height, alpha: size.alpha || alph.length > 0, frame: [...alph, image] }
}

export interface Frame {
  // A still WebP file.
  webp: Buffer
  durationMs: number
}

export interface MuxOptions {
  // 0 plays the animation for ever.
  loops?: number
  // The canvas colour around and under the frames, RGBA, 0..255.
  background?: [number, number, number, number]
}

const maxDuration = 0xffffff

// The frames as one animated WebP: every frame covers the whole canvas, is
// shown for its duration, and replaces the one before (no blending, no
// disposal). All frames have the size of the first.
export function mux(frames: Frame[], o: MuxOptions = {}): Buffer {
  if (frames.length === 0) throw new Error('an animation needs at least one frame')
  const stills = frames.map((f) => still(f.webp))
  const first = stills[0] as Still
  const anmf = stills.map((s, i) => {
    if (s.width !== first.width || s.height !== first.height) throw new Error(`frame ${i} is ${s.width}x${s.height}, not ${first.width}x${first.height} as the first`)
    const duration = frames[i]?.durationMs ?? 0
    if (!Number.isInteger(duration) || duration < 1 || duration > maxDuration) throw new Error(`frame ${i} lasts ${duration} ms: a whole number from 1 to ${maxDuration}`)
    const head = Buffer.alloc(16)
    // X and Y offsets (in units of two pixels) stay 0.
    head.writeUIntLE(s.width - 1, 6, 3)
    head.writeUIntLE(s.height - 1, 9, 3)
    head.writeUIntLE(duration, 12, 3)
    // Reserved (6 bits), blending (1: do not blend), disposal (0: none).
    head[15] = 0b10
    return chunk('ANMF', Buffer.concat([head, ...s.frame.map((c) => chunk(c.fourcc, c.data))]))
  })
  const vp8x = Buffer.alloc(10)
  // Flags: alpha (0x10) when a frame has it, animation (0x02).
  vp8x[0] = 0x02 | (stills.some((s) => s.alpha) ? 0x10 : 0)
  vp8x.writeUIntLE(first.width - 1, 4, 3)
  vp8x.writeUIntLE(first.height - 1, 7, 3)
  const [r, g, b, a] = o.background ?? [255, 255, 255, 255]
  const anim = Buffer.from([b, g, r, a, 0, 0])
  anim.writeUInt16LE(o.loops ?? 0, 4)
  const body = Buffer.concat([Buffer.from('WEBP', 'latin1'), chunk('VP8X', vp8x), chunk('ANIM', anim), ...anmf])
  const head = Buffer.alloc(8)
  head.write('RIFF', 0, 'latin1')
  head.writeUInt32LE(body.length, 4)
  return Buffer.concat([head, body])
}

export interface AnimationFrame {
  x: number
  y: number
  width: number
  height: number
  durationMs: number
  blend: boolean
  dispose: boolean
  // The frame's chunks, by their four-character codes, with their sizes.
  chunks: { fourcc: string; size: number }[]
}

export interface Animation {
  width: number
  height: number
  alpha: boolean
  loops: number
  background: [number, number, number, number]
  // The file's top-level chunks after RIFF WEBP, in order.
  chunks: { fourcc: string; size: number }[]
  frames: AnimationFrame[]
}

// An animated WebP taken apart, or an error saying why it is not one.
export function parse(webp: Buffer): Animation {
  const all = chunks(webp)
  const [vp8x, anim] = all
  if (vp8x?.fourcc !== 'VP8X' || vp8x.data.length !== 10) throw new Error('an animated WebP starts with a 10-byte VP8X chunk')
  const flags = vp8x.data[0] ?? 0
  if (!(flags & 0x02)) throw new Error('the VP8X chunk has no animation flag')
  if (anim?.fourcc !== 'ANIM' || anim.data.length !== 6) throw new Error('the VP8X chunk is followed by a 6-byte ANIM chunk')
  const width = vp8x.data.readUIntLE(4, 3) + 1
  const height = vp8x.data.readUIntLE(7, 3) + 1
  const d = anim.data
  const frames = all
    .slice(2)
    .filter((c) => c.fourcc === 'ANMF')
    .map((c, i): AnimationFrame => {
      if (c.data.length < 16) throw new Error(`ANMF ${i} is shorter than its 16-byte header`)
      const frame: AnimationFrame = {
        x: c.data.readUIntLE(0, 3) * 2,
        y: c.data.readUIntLE(3, 3) * 2,
        width: c.data.readUIntLE(6, 3) + 1,
        height: c.data.readUIntLE(9, 3) + 1,
        durationMs: c.data.readUIntLE(12, 3),
        blend: ((c.data[15] ?? 0) & 0b10) === 0,
        dispose: ((c.data[15] ?? 0) & 0b01) === 1,
        chunks: chunks(c.data.subarray(16), false).map((s) => ({ fourcc: s.fourcc, size: s.data.length })),
      }
      if (frame.x + frame.width > width || frame.y + frame.height > height) throw new Error(`ANMF ${i} reaches outside the ${width}x${height} canvas`)
      const image = frame.chunks.filter((s) => s.fourcc === 'VP8 ' || s.fourcc === 'VP8L')
      if (image.length !== 1) throw new Error(`ANMF ${i} has ${image.length} VP8 or VP8L chunks, not one`)
      return frame
    })
  if (frames.length === 0) throw new Error('the animation has no ANMF frames')
  return {
    width,
    height,
    alpha: (flags & 0x10) !== 0,
    loops: d.readUInt16LE(4),
    background: [d[2] ?? 0, d[1] ?? 0, d[0] ?? 0, d[3] ?? 0],
    chunks: all.map((c) => ({ fourcc: c.fourcc, size: c.data.length })),
    frames,
  }
}

// How long one play of the animation lasts, in milliseconds.
export function totalMs(a: Animation): number {
  return a.frames.reduce((n, f) => n + f.durationMs, 0)
}
