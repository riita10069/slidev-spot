import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, statSync, symlinkSync, writeFileSync } from "node:fs";
import { createServer, type IncomingHttpHeaders } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, describe, it } from "node:test";
import { gunzipSync } from "node:zlib";
import { translator } from "../src/i18n.js";
import type { CliError } from "../src/output.js";
import { pack, slidevPackages } from "../src/publish.js";
import { run } from "../src/run.js";
import { collect } from "../src/tar.js";

const token = "ssp_revoked-or-not_0123456789abcdef";

interface Received {
  method: string;
  url: string;
  headers: IncomingHttpHeaders;
  body: Buffer;
}

interface Reply {
  status: number;
  body: string;
  headers?: Record<string, string>;
}

// A fake slidev-spot in this process: it records every request and answers
// with what the test set.
async function fakeServer(reply: (r: Received) => Reply = created) {
  const received: Received[] = [];
  const server = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      const r = { method: req.method ?? "", url: req.url ?? "", headers: req.headers, body: Buffer.concat(chunks) };
      received.push(r);
      const out = reply(r);
      res.writeHead(out.status, { "content-type": "application/json", ...out.headers });
      res.end(out.body);
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address() as AddressInfo;
  return {
    url: `http://127.0.0.1:${port}`,
    received,
    close: () => new Promise<void>((resolve) => server.close(() => resolve())),
  };
}

// version: what the server says the publish made (1 for a new deck).
function created(r: Received, version = 1): Reply {
  return {
    status: 201,
    body: JSON.stringify({
      id: "d-1",
      name: nameOf(r),
      title: "Quarterly pitch",
      url: "http://spot.example.com/decks/d-1",
      version,
      updatedAt: "2026-12-01T00:00:00Z",
    }),
  };
}

// A deck published again: the server answers 200 with the next version.
function republished(r: Received, version = 3): Reply {
  return { ...created(r, version), status: 200 };
}

function apiError(status: number, code: string): () => Reply {
  return () => ({ status, body: JSON.stringify({ error: { code, message: "server's own words" } }) });
}

// The form the CLI sent, parsed the way a server would.
async function formOf(r: Received): Promise<FormData> {
  return new Response(r.body, { headers: { "content-type": String(r.headers["content-type"]) } }).formData();
}

// The name field, read straight from the raw body (enough for a reply).
function nameOf(r: Received): string {
  const m = /name="name"\r\n\r\n([^\r]*)\r\n/.exec(r.body.toString("utf8"));
  return m?.[1] ?? "";
}

interface Output {
  status: number;
  stdout: string;
  stderr: string;
}

async function cli(args: string[], env: Record<string, string> = {}, cwd = process.cwd()): Promise<Output> {
  let stdout = "";
  let stderr = "";
  const status = await run(args, {
    env: { LANG: "C", ...env },
    cwd,
    stdout: { write: (s: string) => (stdout += s) },
    stderr: { write: (s: string) => (stderr += s) },
  });
  return { status, stdout, stderr };
}

function lines(text: string): string[] {
  return text.split("\n").filter((l) => l !== "");
}

function jsonError(r: Output): { code: string; message: string } {
  assert.equal(r.stderr, "");
  assert.equal(lines(r.stdout).length, 1, r.stdout);
  const body = JSON.parse(r.stdout) as { error?: { code: string; message: string } };
  assert.ok(body.error, r.stdout);
  return body.error;
}

function noToken(r: Output) {
  assert.ok(!(r.stdout + r.stderr).includes(token), r.stdout + r.stderr);
  assert.ok(!(r.stdout + r.stderr).includes("ssp_"), r.stdout + r.stderr);
}

let root: string;
let tmp: string;
const savedTmp = process.env.TMPDIR;

before(() => {
  root = realpathSync(mkdtempSync(join(tmpdir(), "slidev-spot-publish-test-")));
  // The CLI's temporary archive goes here, so the tests can see it is gone.
  tmp = join(root, "tmp");
  mkdirSync(tmp);
  process.env.TMPDIR = tmp;
});

after(() => {
  rmSync(root, { recursive: true, force: true });
  if (savedTmp === undefined) delete process.env.TMPDIR;
  else process.env.TMPDIR = savedTmp;
});

const longPath = `assets/${"d".repeat(60)}/${"f".repeat(80)}.js`;

// A deck directory with slides.md and a built dist with nested directories,
// an empty one, a path over 100 bytes, a non-ASCII name, binary bytes and
// sizes on and off the 512-byte blocks.
function makeDeck(name = "q4-pitch"): { dir: string; dist: string; slides: Buffer } {
  const dir = mkdtempSync(join(root, "deck-"));
  const deck = join(dir, name);
  mkdirSync(deck);
  const slides = Buffer.from("---\r\ntitle: Quarterly pitch\r\n---\r\n\n# 四半期の提案\n\n\u0000\u00ff end without newline", "utf8");
  writeFileSync(join(deck, "slides.md"), slides);
  const dist = join(deck, "dist");
  const files: Record<string, Buffer> = {
    "index.html": Buffer.from("<!doctype html><title>x</title>"),
    "assets/index-abc.js": randomBytes(100_000),
    "assets/block.bin": randomBytes(512),
    "assets/empty.txt": Buffer.alloc(0),
    [longPath]: Buffer.from("long"),
    "a/b/c/deep.css": Buffer.from("body{}"),
    "画像/資料.png": randomBytes(1000),
  };
  for (const [path, bytes] of Object.entries(files)) {
    mkdirSync(join(dist, path, ".."), { recursive: true });
    writeFileSync(join(dist, path), bytes);
  }
  mkdirSync(join(dist, "empty-dir"));
  return { dir: deck, dist, slides };
}

// Every path under dir ("x/" for a directory) with the file's bytes.
function tree(dir: string, rel = ""): Map<string, Buffer | "dir"> {
  const out = new Map<string, Buffer | "dir">();
  for (const name of readdirSync(join(dir, rel)).sort()) {
    const path = rel === "" ? name : `${rel}/${name}`;
    if (statSync(join(dir, path)).isDirectory()) {
      out.set(path + "/", "dir");
      for (const [k, v] of tree(dir, path)) out.set(k, v);
    } else {
      out.set(path, readFileSync(join(dir, path)));
    }
  }
  return out;
}

describe("publish --prebuilt", () => {
  it("uploads name, slides.md and the dist archive with the Bearer token", async () => {
    const server = await fakeServer();
    try {
      const deck = makeDeck();
      const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist], { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token });
      assert.deepEqual(r, {
        status: 0,
        stdout: "http://spot.example.com/decks/d-1\n",
        stderr: 'slidev-spot: published "Quarterly pitch" as the new deck q4-pitch (version 1)\n',
      });

      assert.equal(server.received.length, 1);
      const req = server.received[0]!;
      assert.equal(req.method, "POST");
      assert.equal(req.url, "/api/decks");
      assert.equal(req.headers.authorization, `Bearer ${token}`);
      assert.match(String(req.headers["content-type"]), /^multipart\/form-data; boundary=/);

      const form = await formOf(req);
      assert.deepEqual([...form.keys()].sort(), ["dist", "name", "slides"]);
      assert.equal(form.get("name"), "q4-pitch");
      const slides = form.get("slides") as File;
      assert.equal(slides.name, "slides.md");
      assert.deepEqual(Buffer.from(await slides.arrayBuffer()), deck.slides);

      const tgz = Buffer.from(await (form.get("dist") as File).arrayBuffer());
      const tar = join(root, `got-${Date.now()}.tar`);
      writeFileSync(tar, gunzipSync(tgz));
      const listing = lines(execFileSync("tar", ["-tf", tar], { encoding: "utf8", env: { ...process.env, LC_ALL: "C.UTF-8" } }));
      assert.ok(listing.every((p) => !p.startsWith("./") && !p.startsWith("/")), listing.join("\n"));
      for (const dir of ["a/", "a/b/", "a/b/c/", "assets/", "empty-dir/", "画像/"]) assert.ok(listing.includes(dir), dir);
      assert.ok(listing.includes(longPath));
      const out = mkdtempSync(join(root, "unpacked-"));
      execFileSync("tar", ["-xf", tar, "-C", out]);
      assert.deepEqual(tree(out), tree(deck.dist));
      assert.deepEqual(readdirSync(tmp), [], "the temporary archive is removed");
    } finally {
      await server.close();
    }
  });

  it("prints the deck as one JSON object with --json, also for a replaced deck (200)", async () => {
    const server = await fakeServer((r) => (r.body.includes("again") ? republished(r) : created(r)));
    try {
      const deck = makeDeck();
      const flags = ["--prebuilt", deck.dist, "--json", "--url", server.url, "--token", token];
      const first = await cli(["publish", deck.dir, ...flags]);
      assert.equal(first.status, 0);
      assert.equal(first.stderr, "");
      const want = { id: "d-1", name: "q4-pitch", title: "Quarterly pitch", url: "http://spot.example.com/decks/d-1" };
      assert.deepEqual(JSON.parse(first.stdout), { ...want, created: true, version: 1 });
      const r = await cli(["publish", deck.dir, ...flags, "--name", "again"]);
      assert.equal(r.status, 0);
      assert.equal(r.stderr, "");
      assert.deepEqual(JSON.parse(r.stdout), { ...want, name: "again", created: false, version: 3 });
    } finally {
      await server.close();
    }
  });

  it("says on stderr which deck it published, as which version, in the user's language", async () => {
    const server = await fakeServer((r) => (nameOf(r) === "q4-pitch" ? republished(r) : created(r)));
    try {
      const deck = makeDeck();
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      const replaced = await cli(["publish", deck.dir, "--prebuilt", deck.dist], env);
      assert.deepEqual(replaced, {
        status: 0,
        stdout: "http://spot.example.com/decks/d-1\n",
        stderr: 'slidev-spot: published "Quarterly pitch" as version 3 of your deck q4-pitch\n',
      });
      const ja = { ...env, LANG: "ja_JP.UTF-8" };
      const jaNew = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--name", "新しい名前"], ja);
      assert.equal(jaNew.stdout, "http://spot.example.com/decks/d-1\n");
      assert.equal(jaNew.stderr, "slidev-spot: 「Quarterly pitch」を新しい資料 新しい名前 (版 1) として置きました\n");
      const jaReplaced = await cli(["publish", deck.dir, "--prebuilt", deck.dist], ja);
      assert.equal(jaReplaced.stderr, "slidev-spot: 「Quarterly pitch」を、あなたの資料 q4-pitch の版 3 として置きました\n");
    } finally {
      await server.close();
    }
  });

  it("takes --name, --url and --token over the defaults", async () => {
    const flag = await fakeServer();
    const env = await fakeServer();
    try {
      const deck = makeDeck();
      const r = await cli(
        ["publish", ".", "--prebuilt", "dist", "--name", "販売資料 2026", "--url", flag.url + "//", "--token", "ssp_flag"],
        { SLIDEV_SPOT_URL: env.url, SLIDEV_SPOT_TOKEN: token },
        deck.dir,
      );
      assert.equal(r.status, 0, r.stderr);
      assert.equal(env.received.length, 0);
      assert.equal(flag.received[0]?.url, "/api/decks");
      assert.equal(flag.received[0]?.headers.authorization, "Bearer ssp_flag");
      assert.equal((await formOf(flag.received[0]!)).get("name"), "販売資料 2026");
    } finally {
      await flag.close();
      await env.close();
    }
  });

  it("takes the token from --token alone and trims slashes off SLIDEV_SPOT_URL", async () => {
    const server = await fakeServer();
    try {
      const deck = makeDeck();
      const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--token", token], { SLIDEV_SPOT_URL: server.url + "//" });
      assert.equal(r.status, 0, r.stderr);
      assert.equal(server.received[0]?.url, "/api/decks");
      assert.equal(server.received[0]?.headers.authorization, `Bearer ${token}`);
    } finally {
      await server.close();
    }
  });

  it("masks a token the server echoes back as the deck's name", async () => {
    const server = await fakeServer();
    try {
      const deck = makeDeck();
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      for (const args of [["--name", token], ["--name", token, "--json"]]) {
        const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist, ...args], env);
        assert.equal(r.status, 0, r.stderr);
        noToken(r);
      }
      assert.equal((await formOf(server.received[0]!)).get("name"), token);
    } finally {
      await server.close();
    }
  });

  it("posts under the URL's path", async () => {
    const server = await fakeServer();
    try {
      const deck = makeDeck();
      const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist], {
        SLIDEV_SPOT_URL: server.url + "/spot/",
        SLIDEV_SPOT_TOKEN: token,
      });
      assert.equal(r.status, 0, r.stderr);
      assert.equal(server.received[0]?.url, "/spot/api/decks");
    } finally {
      await server.close();
    }
  });

  it("refuses before any request when slides.md or index.html is missing", async () => {
    const server = await fakeServer();
    try {
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      const noSlides = makeDeck();
      execFileSync("rm", [join(noSlides.dir, "slides.md")]);
      const noIndex = makeDeck();
      execFileSync("rm", [join(noIndex.dist, "index.html")]);
      const slidesDir = makeDeck();
      execFileSync("rm", [join(slidesDir.dir, "slides.md")]);
      mkdirSync(join(slidesDir.dir, "slides.md"));
      const indexDir = makeDeck();
      execFileSync("rm", [join(indexDir.dist, "index.html")]);
      mkdirSync(join(indexDir.dist, "index.html"));

      const cases: [string, string, string, RegExp][] = [
        [noSlides.dir, noSlides.dist, "missing_slides", /has no slides\.md: pass the directory of the Slidev deck$/m],
        [slidesDir.dir, slidesDir.dist, "missing_slides", /has no slides\.md/],
        [noIndex.dir, noIndex.dist, "missing_index", /dist has no index\.html: pass the directory slidev build wrote/],
        [indexDir.dir, indexDir.dist, "missing_index", /has no index\.html/],
        [noIndex.dir, join(noIndex.dir, "nowhere"), "missing_index", /nowhere has no index\.html/],
      ];
      for (const [dir, dist, code, message] of cases) {
        const text = await cli(["publish", dir, "--prebuilt", dist], env);
        assert.equal(text.status, 1);
        assert.equal(text.stdout, "");
        assert.equal(lines(text.stderr).length, 1, text.stderr);
        assert.match(lines(text.stderr)[0] ?? "", message);
        const json = await cli(["publish", dir, "--prebuilt", dist, "--json"], env);
        assert.equal(json.status, 1);
        assert.equal(jsonError(json).code, code);
      }
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });

  it("refuses a symlink in dist before any request, naming its path", async () => {
    const server = await fakeServer();
    try {
      const deck = makeDeck();
      symlinkSync("/etc/passwd", join(deck.dist, "assets", "leak.txt"));
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist], env);
      assert.equal(r.status, 1);
      assert.equal(lines(r.stderr).length, 1);
      assert.match(r.stderr, /cannot upload assets\/leak\.txt in .*dist: it is a symbolic link/);
      assert.equal(jsonError(await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--json"], env)).code, "invalid_archive");
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });
});

// A deck with slides.md and, unless script is null, a stand-in for its
// node_modules/.bin/slidev: a shell script with the given body.
function makeUnbuiltDeck(script: string | null, head = "title: Talk"): { dir: string; slides: Buffer } {
  const dir = join(mkdtempSync(join(root, "unbuilt-")), "talk");
  mkdirSync(dir);
  const slides = Buffer.from(`---\n${head}\n---\n\n# 話\n`, "utf8");
  writeFileSync(join(dir, "slides.md"), slides);
  if (script !== null) {
    mkdirSync(join(dir, "node_modules", ".bin"), { recursive: true });
    const bin = join(dir, "node_modules", ".bin", "slidev");
    writeFileSync(bin, `#!/bin/sh\n${script}\n`);
    chmodSync(bin, 0o755);
  }
  return { dir, slides };
}

// A PATH with a stand-in npx: `... slidev build` "builds" dist/index.html,
// `... slidev --version` fetches; FAIL_FETCH fails the fetch, FAIL_BUILD the build.
function fakeNpx(): string {
  const bin = mkdtempSync(join(root, "npx-"));
  writeFileSync(
    join(bin, "npx"),
    [
      "#!/bin/sh",
      'echo "npx args=[$*] cwd=$(pwd) token=${SLIDEV_SPOT_TOKEN-unset}"',
      "for last; do :; done",
      'if [ "$last" = build ] && [ -n "$FAIL_BUILD" ]; then echo "build error" >&2; exit 1',
      'elif [ "$last" = build ]; then mkdir -p dist && printf \'<!doctype html>\' > dist/index.html',
      'elif [ -n "$FAIL_FETCH" ]; then echo "npm error 404" >&2; exit 1; fi',
      'echo "npx progress $last" >&2',
    ].join("\n") + "\n",
  );
  chmodSync(join(bin, "npx"), 0o755);
  // First on PATH, so it is the npx found; the rest is for its mkdir.
  return `${bin}:${process.env.PATH ?? ""}`;
}

describe("slidevPackages", () => {
  const cases: [string, string, string[]][] = [
    ["no headmatter: the default theme", "# Just a slide\n", ["@slidev/theme-default"]],
    ["no theme: the default theme", "---\ntitle: x\n---\n", ["@slidev/theme-default"]],
    ["an official theme", "---\ntheme: seriph\n---\n", ["@slidev/theme-seriph"]],
    ["quoted, with a comment, CRLF", "---\r\ntheme: 'apple-basic' # nice\r\n---\r\n", ["@slidev/theme-apple-basic"]],
    ["a community short name", "---\ntheme: penguin\n---\n", ["slidev-theme-penguin"]],
    ["a full name", "---\ntheme: slidev-theme-penguin\n---\n", ["slidev-theme-penguin"]],
    ["a scoped name", '---\ntheme: "@acme/slidev-theme-brand"\n---\n', ["@acme/slidev-theme-brand"]],
    ["none", "---\ntheme: none\n---\n", []],
    ["a local theme", "---\ntheme: ./theme\n---\n", []],
    ["a nested local theme", "---\ntheme: themes/acme\n---\n", []],
    ["an absolute path", "---\ntheme: /opt/theme\n---\n", []],
    ["inline addons", "---\ntheme: ./t\naddons: [qrcode, '@acme/addon-x', ./local]\n---\n", ["slidev-addon-qrcode", "@acme/addon-x"]],
    ["listed addons", "---\naddons:\n  - qrcode\n  - slidev-addon-qrcode\ntheme: seriph\n---\n", ["@slidev/theme-seriph", "slidev-addon-qrcode"]],
    ["a list at column 0", "---\naddons:\n- qrcode\ntheme: ./t\n---\n", ["slidev-addon-qrcode"]],
    ["a list past a comment and a blank line", "---\naddons:\n  # the QR code\n  - qrcode\n\n  - '@acme/addon-x' # ours\ntitle: x\n---\n", ["@slidev/theme-default", "slidev-addon-qrcode", "@acme/addon-x"]],
    ["not a package name", "---\ntheme: Bad Name; rm -rf\naddons: [\"a b\"]\n---\n", []],
    ["only the headmatter counts", "---\ntitle: x\n---\n\n---\ntheme: seriph\n---\n", ["@slidev/theme-default"]],
    ["indented keys are not top level", "---\ninfo:\n  theme: seriph\n---\n", ["@slidev/theme-default"]],
  ];
  for (const [name, slides, want] of cases) {
    it(name, () => assert.deepEqual(slidevPackages(slides), want));
  }
});

const standIn = [
  'echo "stand-in args=[$*] cwd=$(pwd) token=${SLIDEV_SPOT_TOKEN-unset}"',
  "mkdir -p dist/assets",
  "printf '<!doctype html><title>talk</title>' > dist/index.html",
  "printf 'console.log(1)' > dist/assets/app.js",
  'echo "stand-in warning" >&2',
].join("\n");

describe("publish without --prebuilt", () => {
  it("runs the deck's slidev build in <dir> and uploads its dist, the build's output on stderr", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck(standIn);
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      const text = await cli(["publish", deck.dir], env);
      assert.equal(text.status, 0, text.stderr);
      assert.equal(text.stdout, "http://spot.example.com/decks/d-1\n");
      // The build's stdout and stderr are two pipes, so their lines may come
      // in either order.
      assert.deepEqual(lines(text.stderr).sort(), [
        'slidev-spot: published "Quarterly pitch" as the new deck talk (version 1)',
        `stand-in args=[build] cwd=${deck.dir} token=unset`,
        "stand-in warning",
      ]);
      assert.equal(lines(text.stderr).at(-1), 'slidev-spot: published "Quarterly pitch" as the new deck talk (version 1)');

      const form = await formOf(server.received[0]!);
      assert.equal(form.get("name"), "talk");
      assert.deepEqual(Buffer.from(await (form.get("slides") as File).arrayBuffer()), deck.slides);
      const tar = join(root, `built-${Date.now()}.tar`);
      writeFileSync(tar, gunzipSync(Buffer.from(await (form.get("dist") as File).arrayBuffer())));
      const out = mkdtempSync(join(root, "unpacked-"));
      execFileSync("tar", ["-xf", tar, "-C", out]);
      assert.deepEqual(tree(out), tree(join(deck.dir, "dist")));
      assert.deepEqual([...tree(out).keys()], ["assets/", "assets/app.js", "index.html"]);

      // --json: stdout is still just the one object.
      const json = await cli(["publish", deck.dir, "--json", "--token", token], { SLIDEV_SPOT_URL: server.url });
      assert.equal(json.status, 0, json.stderr);
      assert.equal(lines(json.stdout).length, 1, json.stdout);
      assert.equal((JSON.parse(json.stdout) as { name: string }).name, "talk");
      assert.match(json.stderr, /^stand-in args=\[build\]/m);
      assert.match(json.stderr, /^stand-in warning$/m);
      noToken(json);
      assert.equal(server.received.length, 2);
    } finally {
      await server.close();
    }
  });

  it("says build_failed after the build's own output when slidev build fails, with no request", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck('echo "compiling"\necho "Error: bad slide" >&2\nexit 3');
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      const text = await cli(["publish", deck.dir], env);
      assert.equal(text.status, 1);
      assert.equal(text.stdout, "");
      const got = lines(text.stderr);
      assert.equal(got.at(-1), `slidev-spot: slidev build failed in ${deck.dir} (exit status 3); its output is above`);
      assert.deepEqual(got.slice(0, -1).sort(), ["Error: bad slide", "compiling"]);

      const json = await cli(["publish", deck.dir, "--json"], env);
      assert.equal(json.status, 1);
      assert.equal(lines(json.stdout).length, 1, json.stdout);
      const body = JSON.parse(json.stdout) as { error: { code: string } };
      assert.equal(body.error.code, "build_failed");
      assert.deepEqual(lines(json.stderr).sort(), ["Error: bad slide", "compiling"]);

      const ja = await cli(["publish", deck.dir], { ...env, LANG: "ja_JP.UTF-8" });
      assert.match(lines(ja.stderr).at(-1) ?? "", /の slidev build が失敗しました \(終了コード 3\)/);
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });

  it("says missing_index when the build wrote no dist/index.html", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck("mkdir -p dist");
      const r = await cli(["publish", deck.dir, "--json"], { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token });
      assert.equal(r.status, 1);
      const error = jsonError(r);
      assert.equal(error.code, "missing_index");
      assert.match(error.message, /^slidev build finished but .*talk\/dist has no index\.html/);
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });

  it("tells the user to run npm install when the deck has a package.json but no slidev, with no request", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck(null);
      writeFileSync(join(deck.dir, "package.json"), '{"dependencies":{"@slidev/cli":"^52.0.0"}}');
      // An npx that would build: it must not be used for a deck with its own packages.
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token, PATH: fakeNpx() };
      const text = await cli(["publish", deck.dir], env);
      assert.equal(text.status, 1);
      assert.equal(text.stdout, "");
      assert.deepEqual(lines(text.stderr), [
        `slidev-spot: ${deck.dir} has a package.json but no node_modules/.bin/slidev: run npm install in ${deck.dir}, or pass --prebuilt <dist>`,
      ]);
      assert.ok(!existsSync(join(deck.dir, "dist")));
      const json = await cli(["publish", deck.dir, "--json"], env);
      assert.equal(json.status, 1);
      assert.equal(jsonError(json).code, "slidev_not_installed");
      const ja = await cli(["publish", deck.dir], { ...env, LANG: "ja_JP.UTF-8" });
      assert.equal(lines(ja.stderr).length, 1);
      assert.match(ja.stderr, /で npm install を実行するか、--prebuilt <dist> を付けてください$/m);
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });

  it("builds a bare slides.md with npx, @slidev/cli and the headmatter's theme, fetching first, then uploads its dist", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck(null, "theme: seriph\naddons: [slidev-addon-qrcode]\ntitle: Talk");
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token, PATH: fakeNpx() };
      const text = await cli(["publish", deck.dir], env);
      assert.equal(text.status, 0, text.stderr);
      assert.equal(text.stdout, "http://spot.example.com/decks/d-1\n");
      const got = lines(text.stderr);
      assert.equal(
        got[0],
        `slidev-spot: ${deck.dir} has no slidev of its own; building it with npx and @slidev/cli @slidev/theme-seriph slidev-addon-qrcode from the npm registry`,
      );
      // Two runs of npx, one after the other: fetch, then build (each run's
      // two streams may interleave, the runs do not).
      const npxArgs = (step: string) =>
        `npx args=[--yes --package @slidev/cli --package @slidev/theme-seriph --package slidev-addon-qrcode -- slidev ${step}] cwd=${deck.dir} token=unset`;
      assert.deepEqual(got.slice(1, 3).sort(), [npxArgs("--version"), "npx progress --version"]);
      assert.deepEqual(got.slice(3, 5).sort(), [npxArgs("build"), "npx progress build"]);
      assert.deepEqual(got.slice(5), ['slidev-spot: published "Quarterly pitch" as the new deck talk (version 1)']);
      const form = await formOf(server.received[0]!);
      assert.deepEqual(Buffer.from(await (form.get("slides") as File).arrayBuffer()), deck.slides);
      const tar = join(root, `npx-${Date.now()}.tar`);
      writeFileSync(tar, gunzipSync(Buffer.from(await (form.get("dist") as File).arrayBuffer())));
      const out = mkdtempSync(join(root, "unpacked-"));
      execFileSync("tar", ["-xf", tar, "-C", out]);
      assert.deepEqual([...tree(out).keys()], ["index.html"]);

      // --json: no note of the CLI's own on stderr, only npx's output.
      const json = await cli(["publish", deck.dir, "--json"], env);
      assert.equal(json.status, 0, json.stderr);
      assert.equal(lines(json.stdout).length, 1, json.stdout);
      assert.deepEqual(lines(json.stderr).map((l) => l.split(" ")[0]).sort(), ["npx", "npx", "npx", "npx"]);

      const ja = await cli(["publish", deck.dir], { ...env, LANG: "ja_JP.UTF-8" });
      assert.match(lines(ja.stderr)[0] ?? "", /には slidev が入っていないので、npm の registry の @slidev\/cli @slidev\/theme-seriph slidev-addon-qrcode を npx で使って build します$/);
      assert.equal(server.received.length, 3);
      noToken(text);
    } finally {
      await server.close();
    }
  });

  it("says build_failed and does not build when npx cannot fetch the packages", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck(null);
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token, PATH: fakeNpx(), FAIL_FETCH: "1" };
      const text = await cli(["publish", deck.dir], env);
      assert.equal(text.status, 1);
      assert.equal(text.stdout, "");
      const got = lines(text.stderr);
      assert.equal(got.length, 4, text.stderr);
      assert.ok(!got.some((l) => l.includes("slidev build")), text.stderr);
      assert.equal(
        got.at(-1),
        "slidev-spot: npx could not fetch @slidev/cli @slidev/theme-default from the npm registry (exit status 1); its output is above: check the network, npm's proxy settings and the theme and addons in the headmatter, or pass --prebuilt <dist>",
      );
      assert.ok(!existsSync(join(deck.dir, "dist")));
      const json = await cli(["publish", deck.dir, "--json"], env);
      assert.equal(json.status, 1);
      // Only npx's own output on stderr.
      assert.equal(lines(json.stderr).length, 2, json.stderr);
      assert.equal((JSON.parse(json.stdout) as { error: { code: string } }).error.code, "build_failed");
      const ja = await cli(["publish", deck.dir], { ...env, LANG: "ja_JP.UTF-8" });
      assert.match(lines(ja.stderr).at(-1) ?? "", /^slidev-spot: npx が npm の registry から @slidev\/cli @slidev\/theme-default を取れませんでした \(終了コード 1\)/);
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });

  it("says build_failed after both npx runs when the build run fails, uploading nothing", async () => {
    const server = await fakeServer();
    try {
      const deck = makeUnbuiltDeck(null);
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token, PATH: fakeNpx(), FAIL_BUILD: "1" };
      const text = await cli(["publish", deck.dir], env);
      assert.equal(text.status, 1);
      assert.equal(text.stdout, "");
      const got = lines(text.stderr);
      assert.equal(got.length, 6, text.stderr);
      assert.ok(got.some((l) => l.endsWith("-- slidev --version] cwd=" + deck.dir + " token=unset")), text.stderr);
      assert.ok(got.some((l) => l.endsWith("-- slidev build] cwd=" + deck.dir + " token=unset")), text.stderr);
      assert.equal(got.at(-1), `slidev-spot: slidev build failed in ${deck.dir} (exit status 1); its output is above`);
      assert.ok(!existsSync(join(deck.dir, "dist")));
      assert.equal(server.received.length, 0);
    } finally {
      await server.close();
    }
  });

  it("says build_failed, naming npx, when a bare slides.md needs npx and there is none", async () => {
    const deck = makeUnbuiltDeck(null);
    const empty = mkdtempSync(join(root, "no-npx-"));
    const r = await cli(["publish", deck.dir, "--json"], { SLIDEV_SPOT_URL: "http://127.0.0.1:1", SLIDEV_SPOT_TOKEN: token, PATH: empty });
    assert.equal(r.status, 1);
    const error = jsonError(r);
    assert.equal(error.code, "build_failed");
    assert.equal(
      error.message,
      `cannot run npx (ENOENT) to build ${deck.dir}: install Node.js with npm, run npm install in ${deck.dir}, or pass --prebuilt <dist>`,
    );
  });

  it("says build_failed when the deck's slidev cannot be run", { skip: process.getuid?.() === 0 }, async () => {
    const deck = makeUnbuiltDeck("exit 0");
    chmodSync(join(deck.dir, "node_modules", ".bin", "slidev"), 0o644);
    const r = await cli(["publish", deck.dir, "--json"], { SLIDEV_SPOT_URL: "http://127.0.0.1:1", SLIDEV_SPOT_TOKEN: token });
    assert.equal(r.status, 1);
    const error = jsonError(r);
    assert.equal(error.code, "build_failed");
    assert.match(error.message, /^cannot run .*node_modules\/\.bin\/slidev \(EACCES\)/);
  });
});

describe("publish failures", () => {
  it("says the token was refused in one line, never printing it", async () => {
    const server = await fakeServer(apiError(401, "invalid_token"));
    try {
      const deck = makeDeck();
      const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
      const text = await cli(["publish", deck.dir, "--prebuilt", deck.dist], env);
      assert.equal(text.status, 1);
      assert.equal(text.stdout, "");
      assert.deepEqual(lines(text.stderr), [
        `slidev-spot: ${server.url} refused the token; it may have expired or been revoked: create one at ${server.url}/settings, or get an OAuth access token without resource or for ${server.url}/api, and set SLIDEV_SPOT_TOKEN`,
      ]);
      noToken(text);

      const json = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--json", "--token", token], env);
      assert.equal(json.status, 1);
      assert.equal(jsonError(json).code, "invalid_token");
      noToken(json);

      const ja = await cli(["publish", deck.dir, "--prebuilt", deck.dist], { ...env, LANG: "ja_JP.UTF-8" });
      assert.equal(ja.status, 1);
      assert.equal(lines(ja.stderr).length, 1);
      assert.match(ja.stderr, /がトークンを受け付けませんでした。期限が切れたか、取り消されたのかもしれません。.*\/settings で作り直すか、resource を付けずに \(または .*\/api に\) OAuth の access token を取り直して/);
      noToken(ja);
    } finally {
      await server.close();
    }
  });

  it("says what each API error means and what to do", async () => {
    const cases: [number, string, RegExp][] = [
      [401, "unauthenticated", /refused the token/],
      [400, "invalid_name", /refused the deck name q4-pitch: .* or pass --name$/m],
      [403, "forbidden", /does not let this account publish decks/],
      [400, "missing_slides", /got no usable slides\.md: check .*q4-pitch\/slides\.md/],
      [400, "missing_index", /found no index\.html at the root of the dist/],
      [400, "invalid_archive", /refused the dist archive/],
      [413, "too_large", /the deck is too large for /],
      [400, "invalid_request", /could not read the upload/],
      [500, "internal", /failed while publishing: try again later/],
      [418, "teapot_mode", /refused the upload with HTTP 418 \(teapot_mode\)/],
      [400, "constructor", /refused the upload with HTTP 400 \(constructor\)/],
    ];
    for (const [status, code, message] of cases) {
      const server = await fakeServer(apiError(status, code));
      try {
        const deck = makeDeck();
        const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
        const text = await cli(["publish", deck.dir, "--prebuilt", deck.dist], env);
        assert.equal(text.status, 1, code);
        assert.equal(lines(text.stderr).length, 1, text.stderr);
        assert.match(text.stderr, message);
        assert.doesNotMatch(text.stderr, /server's own words/);
        const json = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--json"], env);
        assert.equal(json.status, 1);
        assert.equal(jsonError(json).code, code);
        noToken(text);
        noToken(json);
      } finally {
        await server.close();
      }
    }
  });

  it("names the deck in Japanese when the name is refused", async () => {
    const server = await fakeServer(apiError(400, "invalid_name"));
    try {
      const deck = makeDeck();
      const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--name", "x"], {
        SLIDEV_SPOT_URL: server.url,
        SLIDEV_SPOT_TOKEN: token,
        LANG: "ja_JP.UTF-8",
      });
      assert.equal(r.status, 1);
      assert.match(r.stderr, /資料の名前 x を受け付けませんでした。.*--name を付けてください$/m);
    } finally {
      await server.close();
    }
  });

  it("calls anything else an unexpected response", async () => {
    const replies: Reply[] = [
      { status: 502, body: "<html>bad gateway</html>", headers: { "content-type": "text/html" } },
      { status: 200, body: "<html>a different app</html>", headers: { "content-type": "text/html" } },
      { status: 201, body: JSON.stringify({ id: "d-1" }) },
      // A deck without its version: a server from before versions, or not slidev-spot.
      ...[undefined, "2", 0, -1, 1.5, null].map((version) => ({
        status: 200,
        body: JSON.stringify({ id: "d-1", name: "q4-pitch", title: "Quarterly pitch", url: "http://spot.example.com/decks/d-1", version }),
      })),
      { status: 400, body: JSON.stringify({ error: { code: "Not A Code" } }) },
      { status: 404, body: JSON.stringify({ error: "nope" }) },
      { status: 302, body: "", headers: { location: "http://127.0.0.1:1/elsewhere" } },
    ];
    for (const reply of replies) {
      const server = await fakeServer(() => reply);
      try {
        const deck = makeDeck();
        const env = { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token };
        const text = await cli(["publish", deck.dir, "--prebuilt", deck.dist], env);
        assert.equal(text.status, 1);
        assert.deepEqual(lines(text.stderr), [
          `slidev-spot: ${server.url} answered HTTP ${reply.status}, which is not what a slidev-spot server answers: is SLIDEV_SPOT_URL a slidev-spot server?`,
        ]);
        const json = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--json"], env);
        assert.equal(jsonError(json).code, "unexpected_response");
        assert.equal(server.received.length, 2, "the redirect is not followed");
      } finally {
        await server.close();
      }
    }
  });

  it("says the temporary archive cannot be written, before any request", async () => {
    const server = await fakeServer();
    const nowhere = join(root, "no-such-tmp");
    process.env.TMPDIR = nowhere;
    try {
      const deck = makeDeck();
      const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--json"], { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token });
      assert.equal(r.status, 1);
      const error = jsonError(r);
      assert.equal(error.code, "unwritable");
      assert.match(error.message, /cannot write the archive of the dist in the temporary directory .*no-such-tmp \(ENOENT\)/);
      assert.equal(server.received.length, 0);
    } finally {
      process.env.TMPDIR = tmp;
      await server.close();
    }
  });

  it("says the archive cannot be written when the disk is full", { skip: !existsSync("/dev/full") }, async () => {
    const deck = makeDeck();
    const entries = await collect(deck.dist);
    await assert.rejects(pack(entries, deck.dist, "/dev/full", translator("en")), (err: CliError) => {
      assert.equal(err.code, "unwritable");
      assert.match(err.message, /in the temporary directory \/dev \(ENOSPC\)/);
      return true;
    });
  });

  it("names the file in dist that cannot be read", { skip: process.getuid?.() === 0 }, async () => {
    const deck = makeDeck();
    const locked = join(deck.dist, "assets", "index-abc.js");
    chmodSync(locked, 0);
    const entries = await collect(deck.dist);
    await assert.rejects(pack(entries, deck.dist, join(root, `ok-${Date.now()}.tgz`), translator("en")), (err: CliError) => {
      assert.equal(err.code, "unreadable");
      assert.equal(err.message, `cannot read ${locked} (EACCES): check that the file exists and can be read`);
      return true;
    });
    chmodSync(locked, 0o644);
  });

  it("says slides.md cannot be read before any build or request", { skip: process.getuid?.() === 0 }, async () => {
    const server = await fakeServer();
    const deck = makeDeck();
    const marker = join(deck.dir, "built");
    const bin = join(deck.dir, "node_modules", ".bin");
    mkdirSync(bin, { recursive: true });
    writeFileSync(join(bin, "slidev"), `#!/bin/sh\ntouch "${marker}"\n`);
    chmodSync(join(bin, "slidev"), 0o755);
    const slides = join(deck.dir, "slides.md");
    chmodSync(slides, 0);
    const r = await cli(["publish", deck.dir, "--json"], { SLIDEV_SPOT_URL: server.url, SLIDEV_SPOT_TOKEN: token });
    chmodSync(slides, 0o644);
    await server.close();
    assert.equal(r.status, 1);
    const err = jsonError(r);
    assert.equal(err.code, "unreadable");
    assert.match(err.message, /^cannot read .*slides\.md \(EACCES\)/);
    assert.equal(existsSync(marker), false);
    assert.equal(server.received.length, 0);
  });

  it("says the server cannot be reached, without the token", async () => {
    const server = await fakeServer();
    await server.close();
    const deck = makeDeck();
    const r = await cli(["publish", deck.dir, "--prebuilt", deck.dist], {
      SLIDEV_SPOT_URL: `${server.url}/${token}`,
      SLIDEV_SPOT_TOKEN: token,
    });
    assert.equal(r.status, 1);
    assert.equal(lines(r.stderr).length, 1);
    assert.match(r.stderr, /cannot reach http:\/\/127\.0\.0\.1:\d+\/\*\*\* \(ECONNREFUSED\): check SLIDEV_SPOT_URL/);
    noToken(r);
    const json = await cli(["publish", deck.dir, "--prebuilt", deck.dist, "--json", "--url", server.url, "--token", token]);
    assert.equal(jsonError(json).code, "unreachable");
    noToken(json);
    assert.deepEqual(readdirSync(tmp), [], "the temporary archive is removed");
  });
});
