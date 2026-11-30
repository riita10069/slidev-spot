// Uploading a deck: check the deck and the built SPA on disk, pack the SPA
// into a gzip tar in a temporary directory, and POST both to the server's
// /api/decks as multipart/form-data with the token as a Bearer header.
// Without --prebuilt the deck is first built with its own slidev, as
// `slidev build` in the deck's directory, and <dir>/dist is uploaded.

import { spawn } from "node:child_process";
import { createWriteStream, openAsBlob } from "node:fs";
import { mkdtemp, readFile, rm, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { Readable } from "node:stream";
import { pipeline } from "node:stream/promises";
import { createGzip } from "node:zlib";
import type { MessageKey, Translate } from "./i18n.js";
import { CliError, type Published, type Sink } from "./output.js";
import type { PublishRequest } from "./run.js";
import { ChangedWhileReading, collect, tarStream, UnsupportedEntry, type Entry } from "./tar.js";

// Where the build runs: the environment it inherits and where its output goes.
export interface BuildIO {
  env: NodeJS.ProcessEnv;
  stderr: Sink;
}

export async function publish(req: PublishRequest, t: Translate, io: BuildIO): Promise<Published> {
  const slidesPath = join(req.dir, "slides.md");
  if (!(await isFile(slidesPath, t))) {
    throw new CliError("missing_slides", t("local_missing_slides", { dir: req.dir }), 1);
  }
  let dist: string;
  if (req.prebuilt === undefined) {
    await build(req.dir, t, io);
    dist = join(req.dir, "dist");
    if (!(await isFile(join(dist, "index.html"), t))) {
      throw new CliError("missing_index", t("build_missing_index", { dist }), 1);
    }
  } else {
    dist = req.prebuilt;
    if (!(await isFile(join(dist, "index.html"), t))) {
      throw new CliError("missing_index", t("local_missing_index", { dist }), 1);
    }
  }
  const entries = await listDist(dist, t);
  const slides = await readOrFail(slidesPath, t);

  let tmp: string;
  try {
    tmp = await mkdtemp(join(tmpdir(), "slidev-spot-"));
  } catch (err) {
    throw unwritable(tmpdir(), err, t);
  }
  try {
    const archive = join(tmp, "dist.tgz");
    await pack(entries, dist, archive, t);
    const form = new FormData();
    form.set("name", req.name);
    form.set("slides", new Blob([slides]), "slides.md");
    form.set("dist", await openAsBlob(archive, { type: "application/gzip" }), "dist.tgz");
    return await upload(req, form, t);
  } finally {
    await rm(tmp, { recursive: true, force: true });
  }
}

// build runs the deck's own slidev as `slidev build` in dir, with no other
// flags, so the deck builds exactly as it does by hand. Everything it prints
// goes to stderr: stdout carries only the result. The token is left out of
// its environment; the build has no use for it.
async function build(dir: string, t: Translate, io: BuildIO): Promise<void> {
  const win = process.platform === "win32";
  const bin = join(dir, "node_modules", ".bin", win ? "slidev.cmd" : "slidev");
  if (!(await isFile(bin, t))) {
    throw new CliError("slidev_not_installed", t("slidev_not_installed", { dir }), 1);
  }
  const env = { ...io.env };
  delete env.SLIDEV_SPOT_TOKEN;
  const result = await new Promise<{ status: number | null; signal: string | null } | { error: unknown }>((resolve) => {
    // Node runs a .cmd only through the shell, which joins the command line
    // as given, so the path is quoted there.
    const child = win
      ? spawn(`"${bin}"`, ["build"], { cwd: dir, env, stdio: ["ignore", "pipe", "pipe"], shell: true })
      : spawn(bin, ["build"], { cwd: dir, env, stdio: ["ignore", "pipe", "pipe"] });
    for (const out of [child.stdout, child.stderr]) {
      out.setEncoding("utf8");
      out.on("data", (chunk: string) => io.stderr.write(chunk));
    }
    child.on("error", (error) => resolve({ error }));
    // close, not exit: by then all of its output has been passed on.
    child.on("close", (status, signal) => resolve({ status, signal }));
  });
  if ("error" in result) {
    throw new CliError("build_failed", t("build_not_run", { path: bin, reason: errorCode(result.error) }), 1);
  }
  if (result.status !== 0) {
    const status = result.status === null ? String(result.signal) : String(result.status);
    throw new CliError("build_failed", t("build_failed", { dir, status }), 1);
  }
}

function errorCode(err: unknown): string {
  const code = (err as { code?: unknown } | null)?.code;
  return typeof code === "string" ? code : String(err);
}

// Names the file that failed when the error carries it (fs errors do),
// otherwise the given path.
function unreadable(path: string, err: unknown, t: Translate): CliError {
  const failed = (err as { path?: unknown } | null)?.path;
  return new CliError(
    "unreadable",
    t("unreadable", { path: typeof failed === "string" ? failed : path, reason: errorCode(err) }),
    1,
  );
}

function unwritable(path: string, err: unknown, t: Translate): CliError {
  return new CliError("unwritable", t("unwritable", { path, reason: errorCode(err) }), 1);
}

// isFile reports whether path is a regular file (a symlink to one counts);
// false when nothing is there.
async function isFile(path: string, t: Translate): Promise<boolean> {
  try {
    return (await stat(path)).isFile();
  } catch (err) {
    const code = errorCode(err);
    if (code === "ENOENT" || code === "ENOTDIR") return false;
    throw unreadable(path, err, t);
  }
}

async function readOrFail(path: string, t: Translate): Promise<Buffer> {
  try {
    return await readFile(path);
  } catch (err) {
    throw unreadable(path, err, t);
  }
}

async function listDist(dist: string, t: Translate): Promise<Entry[]> {
  try {
    return await collect(dist);
  } catch (err) {
    if (err instanceof UnsupportedEntry) {
      const key = err.kind === "symlink" ? "local_symlink" : "local_special";
      throw new CliError("invalid_archive", t(key, { path: err.path, dist }), 1);
    }
    throw unreadable(dist, err, t);
  }
}

// pack writes the gzip tar of the entries to archive.
export async function pack(entries: readonly Entry[], dist: string, archive: string, t: Translate): Promise<void> {
  // pipeline hands every stream the first error (a write error is even
  // thrown into the source at its yield), so only errors from tarStream's
  // own reads count as reading errors, and only when that is the error the
  // pipeline reports; anything else failed on the way to the archive.
  let readError: unknown;
  async function* source() {
    const tar = tarStream(entries);
    try {
      for (;;) {
        let next: IteratorResult<Buffer>;
        try {
          next = await tar.next();
        } catch (err) {
          readError = err;
          throw err;
        }
        if (next.done) return;
        yield next.value;
      }
    } finally {
      await tar.return(undefined);
    }
  }
  try {
    await pipeline(Readable.from(source()), createGzip(), createWriteStream(archive));
  } catch (err) {
    if (err instanceof ChangedWhileReading) {
      throw new CliError("dist_changed", t("local_changed", { path: err.path, dist }), 1);
    }
    if (err !== readError) throw unwritable(dirname(archive), err, t);
    throw unreadable(dist, err, t);
  }
}

// What a failed fetch says about the network, without its message: that may
// hold the URL or a header. Only an error code such as ECONNREFUSED is kept.
function networkReason(err: unknown): string {
  const cause = (err as { cause?: unknown } | null)?.cause;
  const nested = (cause as { errors?: unknown[] } | null)?.errors?.[0];
  for (const e of [cause, nested, err]) {
    const code = (e as { code?: unknown } | null)?.code;
    if (typeof code === "string" && /^[A-Z][A-Z0-9_]{0,63}$/.test(code)) return code;
  }
  return "fetch failed";
}

// The server's error codes and the message for each; any other code gets
// refused_other.
const refusals: Record<string, MessageKey> = {
  invalid_token: "refused_token",
  unauthenticated: "refused_token",
  invalid_name: "refused_name",
  forbidden: "refused_forbidden",
  missing_slides: "refused_slides",
  missing_index: "refused_index",
  invalid_archive: "refused_archive",
  too_large: "refused_too_large",
  invalid_request: "refused_request",
  internal: "refused_internal",
};

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

async function upload(req: PublishRequest, form: FormData, t: Translate): Promise<Published> {
  const { url } = req;
  // Relative to the URL as a directory, so a server under a path prefix
  // works too.
  const endpoint = new URL("api/decks", url + "/");
  let status: number;
  let text: string;
  try {
    const res = await fetch(endpoint, {
      method: "POST",
      headers: { Authorization: `Bearer ${req.token}`, Accept: "application/json" },
      body: form,
      // A redirect would carry the upload, and maybe the token, elsewhere;
      // it is reported as an unexpected answer instead.
      redirect: "manual",
    });
    status = res.status;
    text = await res.text();
  } catch (err) {
    throw new CliError("unreachable", t("unreachable", { url, reason: networkReason(err) }), 1);
  }
  let body: unknown;
  try {
    body = JSON.parse(text);
  } catch {
    body = undefined;
  }
  if (status === 200 || status === 201) {
    if (isRecord(body) && ["id", "name", "title", "url"].every((k) => typeof body[k] === "string")) {
      return { id: body.id as string, name: body.name as string, title: body.title as string, url: body.url as string };
    }
  } else if (isRecord(body) && isRecord(body.error)) {
    const code = body.error.code;
    if (typeof code === "string" && /^[a-z][a-z0-9_]{0,63}$/.test(code)) {
      const key = Object.hasOwn(refusals, code) ? (refusals[code] as MessageKey) : "refused_other";
      const params = { url, name: req.name, dir: req.dir, status: String(status), code };
      throw new CliError(code, t(key, params), 1);
    }
  }
  throw new CliError("unexpected_response", t("unexpected_response", { url, status: String(status) }), 1);
}
