// What the CLI prints. Text mode: the deck's URL (publish, after one line on
// stderr saying what was published, as which version, and whether it was a
// new deck or a new version of one of the user's decks), the
// decks found (search) or the deleted deck's id (delete, after one line on
// stderr) on stdout, or one error line on stderr. --json: exactly one JSON object on stdout and nothing of the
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
  // false when the name was already taken by one of the user's decks, which
  // this publish gave a new version (the server answered 200, not 201).
  created: boolean;
  // The version this publish made: 1 for a new deck, the next number for a
  // deck published again. Earlier versions stay on the server.
  version: number;
}

// A deck that search found. snippet: the text around the first match in its
// slides.md, when the server gave one.
export interface Found {
  id: string;
  name: string;
  title: string;
  tags: string[];
  url: string;
  snippet?: string;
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

// note: the localized line saying what was published, for text mode.
export function printPublished(io: Streams, json: boolean, deck: Published, note: string): void {
  if (json) {
    const { id, name, title, url, created, version } = deck;
    io.stdout.write(JSON.stringify({ id, name, title, url, created, version }) + "\n");
  } else {
    io.stderr.write(`slidev-spot: ${oneLine(note)}\n`);
    io.stdout.write(deck.url + "\n");
  }
}

// --json: exactly {"id":"<id>","deleted":true}. Text: the note on stderr
// and the id alone on stdout, as publish prints the deck's URL.
export function printDeleted(io: Streams, json: boolean, id: string, note: string): void {
  if (json) {
    io.stdout.write(JSON.stringify({ id, deleted: true }) + "\n");
  } else {
    io.stderr.write(`slidev-spot: ${oneLine(note)}\n`);
    io.stdout.write(id + "\n");
  }
}

export function oneLine(text: string): string {
  return text.replace(/\s*\n\s*/g, " ");
}

// Text mode: per deck its title (with its tags in brackets), then indented
// the address of its page and the snippet, a blank line between decks. No
// decks prints nothing on stdout and the note on stderr; it is not a failure.
// --json: {"decks":[...]}, also when there are none.
export function printFound(io: Streams, json: boolean, decks: readonly Found[], none: string): void {
  if (json) {
    io.stdout.write(JSON.stringify({ decks }) + "\n");
    return;
  }
  if (decks.length === 0) {
    io.stderr.write(`slidev-spot: ${none}\n`);
    return;
  }
  const blocks = decks.map((d) => {
    const lines = [d.tags.length > 0 ? `${d.title} [${d.tags.join(", ")}]` : d.title, `  ${d.url}`];
    for (const line of d.snippet?.split("\n") ?? []) lines.push(`  ${line}`.trimEnd());
    return lines.join("\n");
  });
  io.stdout.write(blocks.join("\n\n") + "\n");
}

export function printError(io: Streams, json: boolean, err: CliError): void {
  // One line, whatever the message holds.
  const message = oneLine(err.message);
  if (json) {
    io.stdout.write(JSON.stringify({ error: { code: err.code, message } }) + "\n");
  } else {
    io.stderr.write(`slidev-spot: ${message}\n`);
  }
}
