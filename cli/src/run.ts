// The whole program, without touching process: run() takes the arguments, the
// environment and the streams, and returns the exit status. cli.ts wires it to
// the real process; the tests also run it as a child process.

import { basename, resolve } from "node:path";
import { parseArgs } from "node:util";
import { pickLang, translator, type Translate } from "./i18n.js";
import { confirmDelete, deleteDeck, type DeleteRequest } from "./delete.js";
import { CliError, printDeleted, printError, printFound, printPublished, type Streams } from "./output.js";
import { publish } from "./publish.js";
import { search, type SearchRequest } from "./search.js";

export interface IO extends Streams {
  env: NodeJS.ProcessEnv;
  cwd: string;
  // How delete asks before deleting. interactive: there is a terminal to ask
  // on. ask writes the question (on stderr) and resolves to the answer, or to
  // undefined at the end of the input. Without it, nothing is asked.
  prompt?: Prompt;
}

export interface Prompt {
  interactive: boolean;
  ask(question: string): Promise<string | undefined>;
}

// What the command line asked for, before the environment fills in the rest.
export type Command =
  | { kind: "help" }
  | { kind: "publish"; dir: string; url?: string; token?: string; name?: string; prebuilt?: string }
  | { kind: "search"; words: string[]; url?: string; token?: string; tag?: string }
  | { kind: "delete"; deck: string; url?: string; token?: string; yes: boolean };

// A publish with everything it needs.
export interface PublishRequest {
  dir: string;
  url: string;
  token: string;
  name: string;
  prebuilt?: string;
}

const options = {
  url: { type: "string" },
  token: { type: "string" },
  name: { type: "string" },
  prebuilt: { type: "string" },
  tag: { type: "string" },
  yes: { type: "boolean", short: "y" },
  json: { type: "boolean" },
  help: { type: "boolean", short: "h" },
} as const;

type OptionName = keyof typeof options;

// The options only one command takes.
const only: Partial<Record<OptionName, Command["kind"]>> = { name: "publish", prebuilt: "publish", tag: "search", yes: "delete" };

function isOption(name: string): name is OptionName {
  return Object.hasOwn(options, name);
}

function usage(message: string): CliError {
  return new CliError("usage", message, 2);
}

// --json decides how even a broken command line is reported, so it is looked
// for on its own, before anything else is checked.
export function wantsJSON(argv: readonly string[]): boolean {
  const end = argv.indexOf("--");
  return (end === -1 ? argv : argv.slice(0, end)).includes("--json");
}

// Messages name options by how they were typed but never repeat an option's
// value or a positional argument: either could be the token, put in the wrong
// place. (run() also masks the token in anything printed after parsing.)
export function parseCommandLine(argv: readonly string[], t: Translate): Command {
  const { tokens } = parseArgs({
    args: [...argv],
    options,
    strict: false,
    allowPositionals: true,
    tokens: true,
  });
  const values: Partial<Record<OptionName, string | true>> = {};
  const typed: Partial<Record<OptionName, string>> = {};
  const positionals: string[] = [];
  for (const token of tokens) {
    if (token.kind === "positional") {
      positionals.push(token.value);
      continue;
    }
    if (token.kind !== "option") continue;
    if (!isOption(token.name)) throw usage(t("unknown_option", { option: token.rawName }));
    if (options[token.name].type === "boolean") {
      if (token.value !== undefined) throw usage(t("takes_no_value", { option: token.rawName }));
      values[token.name] = true;
      typed[token.name] = token.rawName;
      continue;
    }
    // parseArgs takes the next argument as the value even when it is another
    // option, as in `--url --json`; that is a missing value.
    if (token.value === undefined || (!token.inlineValue && token.value.startsWith("-"))) {
      throw usage(t("needs_value", { option: token.rawName }));
    }
    values[token.name] = token.value;
    typed[token.name] = token.rawName;
  }
  const [command, ...args] = positionals;
  if (values.help || command === "help") return { kind: "help" };
  if (command === undefined) throw usage(t("no_command"));
  if (command !== "publish" && command !== "search" && command !== "delete") throw usage(t("unknown_command"));
  for (const [name, kind] of Object.entries(only)) {
    const option = typed[name as OptionName];
    if (kind !== command && option !== undefined) throw usage(t("not_for_command", { option, command }));
  }
  const str = (name: OptionName) => {
    const v = values[name];
    return typeof v === "string" ? v : undefined;
  };
  if (command === "search") return { kind: "search", words: args, url: str("url"), token: str("token"), tag: str("tag") };
  if (command === "delete") {
    const [deck, ...rest] = args;
    if (deck === undefined || deck === "") throw usage(t("delete_no_deck"));
    if (rest.length > 0) throw usage(t("delete_extra_arguments"));
    return { kind: "delete", deck: deckIdOf(deck, t), url: str("url"), token: str("token"), yes: values.yes === true };
  }
  const [dir, ...rest] = args;
  if (dir === undefined || dir === "") throw usage(t("no_dir"));
  if (rest.length > 0) throw usage(t("extra_arguments"));
  return { kind: "publish", dir, url: str("url"), token: str("token"), name: str("name"), prebuilt: str("prebuilt") };
}

// A deck id is what the server makes (internal/decks newID): 16 lowercase
// hex digits.
const deckID = /^[0-9a-f]{16}$/;

// The id of the deck named on the command line: the id itself, or the
// address of the deck's page as publish and search print it,
// <PUBLIC_URL>/decks/<id> (a trailing slash allowed, no query or fragment).
// The address's host is not checked: the request goes to --url or
// SLIDEV_SPOT_URL, which may differ from PUBLIC_URL behind a proxy. The
// argument itself is never echoed; it could be a token typed in the wrong
// place.
export function deckIdOf(arg: string, t: Translate): string {
  if (deckID.test(arg)) return arg;
  if (/^https?:\/\//i.test(arg) && !arg.includes("?") && !arg.includes("#")) {
    try {
      const id = /\/decks\/([0-9a-f]{16})\/?$/.exec(new URL(arg).pathname)?.[1];
      if (id !== undefined) return id;
    } catch {
      // not a URL
    }
  }
  throw usage(t("delete_invalid_deck"));
}

function given(value: string | undefined): string | undefined {
  const v = value?.trim();
  return v === undefined || v === "" ? undefined : v;
}

function isHTTP(url: string): boolean {
  try {
    const { protocol } = new URL(url);
    return protocol === "http:" || protocol === "https:";
  } catch {
    return false;
  }
}

// The server and the token of either command. Flags beat the environment;
// an empty value counts as not given.
function resolveServer(command: { url?: string; token?: string }, env: NodeJS.ProcessEnv, t: Translate) {
  const url = (given(command.url) ?? given(env.SLIDEV_SPOT_URL))?.replace(/\/+$/, "");
  if (url === undefined || url === "") throw new CliError("missing_url", t("missing_url"), 2);
  if (!isHTTP(url)) throw new CliError("invalid_url", t("invalid_url"), 2);
  const token = given(command.token) ?? given(env.SLIDEV_SPOT_TOKEN);
  if (token === undefined) throw new CliError("missing_token", t("missing_token", { url }), 2);
  return { url, token };
}

export function resolvePublish(
  command: Extract<Command, { kind: "publish" }>,
  env: NodeJS.ProcessEnv,
  cwd: string,
  t: Translate,
): PublishRequest {
  const { url, token } = resolveServer(command, env, t);
  const dir = resolve(cwd, command.dir);
  const name = given(command.name) ?? basename(dir);
  // basename of the filesystem root is empty.
  if (name === "") throw usage(t("no_name"));
  // A path is taken as typed, like <dir>; only an empty one counts as not given.
  const prebuilt =
    command.prebuilt === undefined || command.prebuilt === "" ? undefined : resolve(cwd, command.prebuilt);
  return { dir, url, token, name, ...(prebuilt === undefined ? {} : { prebuilt }) };
}

// The words as one string and the tag, trimmed; "" when not given.
export function resolveSearch(command: Extract<Command, { kind: "search" }>, env: NodeJS.ProcessEnv, t: Translate): SearchRequest {
  return { ...resolveServer(command, env, t), words: command.words.join(" ").trim(), tag: command.tag?.trim() ?? "" };
}

// The server, the token and the deck's id, and whether --yes was given.
export function resolveDelete(command: Extract<Command, { kind: "delete" }>, env: NodeJS.ProcessEnv, t: Translate): DeleteRequest {
  return { ...resolveServer(command, env, t), id: command.deck, yes: command.yes };
}

function mask(text: string, secrets: readonly (string | undefined)[]): string {
  let out = text;
  for (const secret of secrets) if (secret !== undefined) out = out.replaceAll(secret, "***");
  return out.replace(/ssp_[A-Za-z0-9_-]+/g, "***");
}

export async function run(argv: readonly string[], io: IO): Promise<number> {
  const t = translator(pickLang(io.env));
  const json = wantsJSON(argv);
  // The URL and the name are echoed in messages; a token typed there by
  // mistake must not be. Known tokens are masked, and so is anything shaped
  // like one (the server's tokens are ssp_ and base64url).
  const secrets = [given(io.env.SLIDEV_SPOT_TOKEN)];
  try {
    const command = parseCommandLine(argv, t);
    if (command.kind === "help") {
      io.stdout.write((json ? JSON.stringify({ help: t("help") }) : t("help")) + "\n");
      return 0;
    }
    secrets.push(given(command.token));
    const masked = (s: string) => mask(s, secrets);
    if (command.kind === "search") {
      const req = resolveSearch(command, io.env, t);
      // The server echoes what was published, which could hold a token.
      const decks = (await search(req, t)).map((d) => ({
        ...d,
        id: masked(d.id),
        name: masked(d.name),
        title: masked(d.title),
        tags: d.tags.map(masked),
        url: masked(d.url),
        ...(d.snippet === undefined ? {} : { snippet: masked(d.snippet) }),
      }));
      printFound(io, json, decks, t(req.words === "" && req.tag === "" ? "no_decks" : "no_match"));
      return 0;
    }
    if (command.kind === "delete") {
      const req = resolveDelete(command, io.env, t);
      // --json promises nothing of the CLI's own on stderr, so it never asks.
      // Nothing is sent before it is decided whether to ask.
      const prompt = io.prompt?.interactive === true && !json ? io.prompt : undefined;
      if (!req.yes && prompt === undefined) throw usage(t("delete_needs_yes"));
      if (!req.yes && prompt !== undefined) await confirmDelete(req, t, prompt, masked);
      await deleteDeck(req, t);
      printDeleted(io, json, req.id, t("delete_done", { id: req.id }));
      return 0;
    }
    const deck = await publish(resolvePublish(command, io.env, io.cwd, t), t, { env: io.env, stderr: io.stderr, json });
    // The server echoes the name, which could be a token typed as --name.
    const shown = {
      id: masked(deck.id),
      name: masked(deck.name),
      title: masked(deck.title),
      url: masked(deck.url),
      created: deck.created,
      version: deck.version,
    };
    const params = { title: shown.title, name: shown.name, version: String(shown.version) };
    printPublished(io, json, shown, t(shown.created ? "published_new" : "published_replaced", params));
    return 0;
  } catch (err) {
    // Anything unexpected is still reported in the chosen shape.
    const failure = err instanceof CliError ? err : new CliError("internal", String(err), 1);
    printError(io, json, new CliError(failure.code, mask(failure.message, secrets), failure.exitCode));
    return failure.exitCode;
  }
}
