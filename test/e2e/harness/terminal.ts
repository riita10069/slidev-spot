// Runs a command on a pseudo-terminal, as a person at a terminal does, and
// answers its one [y/N] question. python3's pty module gives the terminal
// (no npm dependency): the command's stdin, stdout and stderr are the
// terminal, so it sees isTTY on all three, and its output comes back with
// stdout and stderr merged and \n written as \r\n.
import { spawn } from 'node:child_process'

// The relay python3 runs: it starts argv[1:] on a new pseudo-terminal,
// copies the terminal's output to its stdout and its stdin to the terminal.
// When its stdin ends it types Ctrl-D (end of input at the start of a line)
// once. It ends with the command's exit status, or by the command's signal.
// On SIGTERM it kills the command's process group first.
const relay = `
import os, pty, select, signal, sys
pid, fd = pty.fork()
if pid == 0:
    try:
        os.execvp(sys.argv[1], sys.argv[1:])
    except OSError as err:
        os.write(2, ('cannot run %s: %s\\n' % (sys.argv[1], err)).encode())
        os._exit(127)
# SIGTERM (the run took too long) kills the command's process group: the
# command, which leads its own session on the terminal, and what it started.
def stop(signum, frame):
    try:
        os.killpg(pid, signal.SIGKILL)
        os.waitpid(pid, 0)
    except OSError:
        pass
    os._exit(128 + signum)
signal.signal(signal.SIGTERM, stop)
reading = True
while True:
    ready = select.select([fd, 0] if reading else [fd], [], [])[0]
    if 0 in ready:
        data = os.read(0, 65536)
        if data:
            os.write(fd, data)
        else:
            reading = False
            os.write(fd, b'\\x04')
    if fd in ready:
        try:
            data = os.read(fd, 65536)
        except OSError:
            data = b''
        if not data:
            break
        os.write(1, data)
status = os.waitpid(pid, 0)[1]
if os.WIFSIGNALED(status):
    signal.signal(os.WTERMSIG(status), signal.SIG_DFL)
    os.kill(os.getpid(), os.WTERMSIG(status))
sys.exit(os.waitstatus_to_exitcode(status))
`

export interface TerminalRun {
  // The exit status, null when the command was ended by a signal.
  status: number | null
  // Everything the terminal showed: stdout, stderr and the echo of what was
  // typed, with \r\n line ends.
  output: string
}

export interface TerminalOptions {
  // Typed, then Enter, once the output shows [y/N]. Without it nothing is
  // typed and input is closed (Ctrl-D) when the question shows.
  answer?: string
  env?: NodeJS.ProcessEnv
  cwd?: string
  // How long to wait for the question. When it does not show by then,
  // input is closed (Ctrl-D) and the command is left to end.
  questionTimeoutMs?: number
  // How long the whole run may take: then the command and what it started
  // (its process group) are killed and the run fails.
  timeoutMs?: number
}

const question = '[y/N]'

// Runs file with args on a pseudo-terminal. Resolves when the command ends.
export function onTerminal(file: string, args: string[], options: TerminalOptions = {}): Promise<TerminalRun> {
  const { answer, env = process.env, cwd, questionTimeoutMs = 60_000, timeoutMs = 120_000 } = options
  return new Promise((resolve, reject) => {
    const child = spawn('python3', ['-c', relay, file, ...args], { cwd, env, stdio: ['pipe', 'pipe', 'pipe'] })
    let output = ''
    let errors = ''
    let open = true
    const closeInput = () => {
      if (!open) return
      open = false
      child.stdin.end()
    }
    // Writes after the command ended fail with EPIPE: nothing is waiting
    // for them any more.
    child.stdin.on('error', () => {})
    const asked = setTimeout(closeInput, questionTimeoutMs)
    let late = false
    const killed = setTimeout(() => {
      late = true
      child.kill('SIGTERM')
      // The relay ends at once on SIGTERM; should it not, it is killed.
      setTimeout(() => child.kill('SIGKILL'), 5_000).unref()
    }, timeoutMs)
    child.stdout.setEncoding('utf8')
    child.stdout.on('data', (chunk: string) => {
      output += chunk
      if (open && output.includes(question)) {
        clearTimeout(asked)
        if (answer === undefined) {
          closeInput()
        } else {
          // Enter on a terminal sends \r. Input stays open: a Ctrl-D right
          // after the answer would reach the command as a second key.
          open = false
          child.stdin.write(`${answer}\r`)
        }
      }
    })
    child.stderr.setEncoding('utf8')
    child.stderr.on('data', (chunk: string) => {
      errors += chunk
    })
    child.on('error', (err: NodeJS.ErrnoException) => {
      clearTimeout(asked)
      clearTimeout(killed)
      reject(err.code === 'ENOENT' ? new Error('running a command on a terminal needs python3 (its pty module) on PATH, and there is no python3') : err)
    })
    child.on('close', (code, signal) => {
      clearTimeout(asked)
      clearTimeout(killed)
      // The relay itself failed (python3 without pty, a broken relay): its
      // own error, not the command's output.
      if (late) {
        reject(new Error(`${file} did not end within ${timeoutMs / 1000} s on the terminal; it showed: ${output}`))
        return
      }
      if (errors !== '') {
        reject(new Error(`the terminal relay (python3) failed: ${errors.trim()}`))
        return
      }
      resolve({ status: signal === null ? code : null, output })
    })
  })
}
