// The terminal half of the README's demo, pure: the palette taken from the
// UI's design tokens, the CLI's output split into lines with the time each
// arrived, the frames that type the commands and then show the output at
// its pace, and the page (for page.setContent) that draws one frame. The
// browser and the product are in demo.ts.

// The UI's light colours: the first :root block of ui/src/styles/tokens.css.
export interface Palette {
  bg: string
  surface: string
  border: string
  text: string
  muted: string
  subtle: string
  accent: string
}

export function palette(tokensCss: string): Palette {
  const root = /:root\s*{([^}]*)}/.exec(tokensCss)?.[1]
  if (root === undefined) throw new Error('tokens.css has no :root block')
  const color = (name: string) => {
    const value = new RegExp(`--color-${name}:\\s*(#[0-9a-fA-F]{6})\\s*;`).exec(root)?.[1]
    if (value === undefined) throw new Error(`tokens.css :root has no --color-${name}`)
    return value.toLowerCase()
  }
  return {
    bg: color('bg'),
    surface: color('surface'),
    border: color('border'),
    text: color('text'),
    muted: color('text-muted'),
    subtle: color('text-subtle'),
    accent: color('accent'),
  }
}

export type Stream = 'stdout' | 'stderr'

// What a process wrote, in the order it arrived, and when (milliseconds
// after it started).
export interface Output {
  stream: Stream
  chunk: string
  atMs: number
}

export interface Line {
  kind: 'command' | Stream
  text: string
  // When the line was complete: its newline arrived (or the process ended).
  atMs: number
}

// Colour and cursor codes, which a CLI may write even to a pipe.
const ansi = /\x1b\[[0-9;?]*[A-Za-z]/g

// The output as lines, each timed by its newline; a last line without one
// ends at endMs. Lines of the two streams interleave as they arrived.
export function lines(output: Output[], endMs: number): Line[] {
  const out: Line[] = []
  const pending: Record<Stream, string> = { stdout: '', stderr: '' }
  for (const o of output) {
    const parts = (pending[o.stream] + o.chunk).split('\n')
    pending[o.stream] = parts.pop() ?? ''
    for (const text of parts) out.push({ kind: o.stream, text: text.replace(ansi, '').replace(/\r$/, ''), atMs: o.atMs })
  }
  for (const stream of ['stdout', 'stderr'] as const) {
    if (pending[stream] !== '') out.push({ kind: stream, text: pending[stream].replace(ansi, ''), atMs: endMs })
  }
  return out
}

// How long the terminal frames stay, in milliseconds: the empty prompt, each
// typed command, and the last frame. The pause before each output line is
// the real one, kept between minGap and maxGap so a slow download does not
// fill the demo and lines that came together can still be read one by one.
export const terminalTiming = { prompt: 700, command: 800, minGap: 350, maxGap: 1500, end: 1800 } as const

export interface TerminalFrame {
  lines: Line[]
  // The prompt waiting for the next command, after the lines.
  prompt: boolean
  durationMs: number
}

export function gap(ms: number): number {
  return Math.round(Math.min(terminalTiming.maxGap, Math.max(terminalTiming.minGap, ms)))
}

// The frames: an empty prompt, then each command typed (one frame each),
// then each output line as it came, and a last frame with the next prompt.
export function terminalFrames(commands: string[], output: Line[]): TerminalFrame[] {
  const typed: Line[] = commands.map((text) => ({ kind: 'command', text, atMs: 0 }))
  const frames: TerminalFrame[] = [{ lines: [], prompt: true, durationMs: terminalTiming.prompt }]
  typed.forEach((_, i) => {
    const last = i === typed.length - 1
    frames.push({ lines: typed.slice(0, i + 1), prompt: false, durationMs: last && output[0] !== undefined ? gap(output[0].atMs) : terminalTiming.command })
  })
  output.forEach((line, j) => {
    const next = output[j + 1]
    frames.push({ lines: [...typed, ...output.slice(0, j + 1)], prompt: next === undefined, durationMs: next === undefined ? terminalTiming.end : gap(next.atMs - line.atMs) })
  })
  if (output.length === 0) frames.push({ lines: typed, prompt: true, durationMs: terminalTiming.end })
  return frames
}

function escape(s: string): string {
  return s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c] ?? c)
}

// A monospace font every system has one of.
export const monospace = 'ui-monospace, "SF Mono", SFMono-Regular, Menlo, Consolas, "DejaVu Sans Mono", "Liberation Mono", monospace'

// One frame as a whole page: a terminal window on the app's background, its
// title the directory, the prompt in the accent, standard error in the muted
// grey, and a block cursor after the last command or prompt.
export function terminalPage(p: Palette, title: string, prompt: string, frame: TerminalFrame): string {
  const cursor = '<span class="cursor"></span>'
  const rows = frame.lines.map((l, i) => {
    const end = !frame.prompt && i === frame.lines.length - 1 && l.kind === 'command' ? cursor : ''
    if (l.kind === 'command') return `<div class="line"><span class="prompt">${escape(prompt)}</span> ${escape(l.text)}${end}</div>`
    return `<div class="line ${l.kind}">${escape(l.text) || '&nbsp;'}</div>`
  })
  if (frame.prompt) rows.push(`<div class="line"><span class="prompt">${escape(prompt)}</span> ${cursor}</div>`)
  return `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>${escape(title)}</title><style>
  html, body { margin: 0; height: 100%; }
  body { display: flex; align-items: center; justify-content: center; background: ${p.bg}; font-family: ${monospace}; }
  .window { width: 90%; min-height: 60%; box-sizing: border-box; background: ${p.surface}; color: ${p.text};
    border: 1px solid ${p.border}; border-radius: 16px; box-shadow: 0 1px 2px rgb(0 0 0 / 0.04), 0 24px 48px -20px rgb(0 0 0 / 0.18); overflow: hidden; }
  .title { padding: 16px 24px; border-bottom: 1px solid ${p.border}; color: ${p.subtle}; font-size: 17px; text-align: center; }
  .body { padding: 28px 32px; font-size: 23px; line-height: 1.6; }
  .line { white-space: pre-wrap; overflow-wrap: anywhere; }
  .prompt { color: ${p.accent}; font-weight: 600; }
  .stderr { color: ${p.muted}; }
  .cursor { display: inline-block; width: 0.6em; height: 1.15em; vertical-align: -0.2em; background: ${p.text}; opacity: 0.7; }
</style></head><body><main class="window"><div class="title">${escape(title)}</div><div class="body">${rows.join('')}</div></main></body></html>`
}
