// The whole program, without touching process: run() takes the arguments, the
// environment and the streams, and returns the exit status. cli.ts wires it to
// the real process; the tests also run it as a child process.

import { basename, resolve } from "node:path";
import { parseArgs } from "node:util";
import { pickLang, translator, type Translate } from "./i18n.js";
import { CliError, printError, printPublished, type Streams } from "./output.js";
import { publish } from "./publish.js";

export interface IO extends Streams {
  env: NodeJS.ProcessEnv;
  cwd: string;
}

// What the command line asked for, before the environment fills in the rest.
export type Command =
  | { kind: "help" }
  | { kind: "publish"; dir: string; url?: string; token?: string; name?: string; prebuilt?: string };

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
  json: { type: "boolean" },
  help: { type: "boolean", short: "h" },
} as const;

type OptionName = keyof typeof options;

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
      continue;
    }
    // parseArgs takes the next argument as the value even when it is another
    // option, as in `--url --json`; that is a missing value.
    if (token.value === undefined || (!token.inlineValue && token.value.startsWith("-"))) {
      throw usage(t("needs_value", { option: token.rawName }));
    }
    values[token.name] = token.value;
  }
  if (values.help) return { kind: "help" };

  const [command, dir, ...rest] = positionals;
  if (command === undefined) throw usage(t("no_command"));
  if (command !== "publish") throw usage(t("unknown_command"));
  if (dir === undefined || dir === "") throw usage(t("no_dir"));
  if (rest.length > 0) throw usage(t("extra_arguments"));
  const str = (name: OptionName) => {
    const v = values[name];
    return typeof v === "string" ? v : undefined;
  };
  return { kind: "publish", dir, url: str("url"), token: str("token"), name: str("name"), prebuilt: str("prebuilt") };
}

function given(value: string | undefined): string | undefined {
  const v = value?.trim();
  return v === undefined || v === "" ? undefined : v;
}

// Flags beat the environment; an empty value counts as not given.
export function resolvePublish(
  command: Extract<Command, { kind: "publish" }>,
  env: NodeJS.ProcessEnv,
  cwd: string,
  t: Translate,
): PublishRequest {
  const url = (given(command.url) ?? given(env.SLIDEV_SPOT_URL))?.replace(/\/+$/, "");
  if (url === undefined || url === "") throw new CliError("missing_url", t("missing_url"), 2);
  const token = given(command.token) ?? given(env.SLIDEV_SPOT_TOKEN);
  if (token === undefined) throw new CliError("missing_token", t("missing_token", { url }), 2);
  const dir = resolve(cwd, command.dir);
  const name = given(command.name) ?? basename(dir);
  // basename of the filesystem root is empty.
  if (name === "") throw usage(t("no_name"));
  // A path is taken as typed, like <dir>; only an empty one counts as not given.
  const prebuilt =
    command.prebuilt === undefined || command.prebuilt === "" ? undefined : resolve(cwd, command.prebuilt);
  return { dir, url, token, name, ...(prebuilt === undefined ? {} : { prebuilt }) };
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
    const deck = await publish(resolvePublish(command, io.env, io.cwd, t), t);
    printPublished(io, json, deck);
    return 0;
  } catch (err) {
    // Anything unexpected is still reported in the chosen shape.
    const failure = err instanceof CliError ? err : new CliError("internal", String(err), 1);
    let message = failure.message;
    for (const secret of secrets) if (secret !== undefined) message = message.replaceAll(secret, "***");
    message = message.replace(/ssp_[A-Za-z0-9_-]+/g, "***");
    printError(io, json, new CliError(failure.code, message, failure.exitCode));
    return failure.exitCode;
  }
}
