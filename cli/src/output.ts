// What the CLI prints. Text mode: the deck's URL on stdout, or one error line
// on stderr. --json: exactly one JSON object on stdout and nothing of the
// CLI's own on stderr, so an agent can parse stdout whatever happened
// (--help --json gives {"help": "..."}). In both modes the output of the
// deck's slidev build, when the CLI runs it, goes to stderr.

export interface Sink {
  write(chunk: string): unknown;
}

export interface Streams {
  stdout: Sink;
  stderr: Sink;
}

export interface Published {
  id: string;
  name: string;
  title: string;
  url: string;
}

// An expected failure: a stable code for --json, a localized message for
// people, and the exit status (2 for the command line, 1 for the rest).
export class CliError extends Error {
  readonly code: string;
  readonly exitCode: number;

  constructor(code: string, message: string, exitCode: number) {
    super(message);
    this.name = "CliError";
    this.code = code;
    this.exitCode = exitCode;
  }
}

export function printPublished(io: Streams, json: boolean, deck: Published): void {
  if (json) {
    const { id, name, title, url } = deck;
    io.stdout.write(JSON.stringify({ id, name, title, url }) + "\n");
  } else {
    io.stdout.write(deck.url + "\n");
  }
}

export function printError(io: Streams, json: boolean, err: CliError): void {
  // One line, whatever the message holds.
  const message = err.message.replace(/\s*\n\s*/g, " ");
  if (json) {
    io.stdout.write(JSON.stringify({ error: { code: err.code, message } }) + "\n");
  } else {
    io.stderr.write(`slidev-spot: ${message}\n`);
  }
}
