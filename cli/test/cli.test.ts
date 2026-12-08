import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, realpathSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, it } from "node:test";
import { fileURLToPath } from "node:url";
import { translator } from "../src/i18n.js";
import { resolvePublish } from "../src/run.js";

const cli = fileURLToPath(new URL("../src/cli.js", import.meta.url));
const token = "ssp_secret-token-value";

interface Result {
  status: number | null;
  stdout: string;
  stderr: string;
}

// Runs the built CLI with only PATH and the given variables in its
// environment, so the caller's LANG or SLIDEV_SPOT_* never leak in.
function cliRun(args: string[], env: Record<string, string> = {}, cwd?: string): Result {
  const r = spawnSync(process.execPath, [cli, ...args], {
    env: { PATH: process.env.PATH ?? "", LANG: "C", ...env },
    cwd,
    encoding: "utf8",
  });
  return { status: r.status, stdout: r.stdout, stderr: r.stderr };
}

function lines(text: string): string[] {
  return text.split("\n").filter((l) => l !== "");
}

// --json: exactly one JSON object on stdout, nothing on stderr.
function jsonOf(r: Result): { error?: { code: string; message: string } } {
  assert.equal(r.stderr, "");
  assert.equal(lines(r.stdout).length, 1, r.stdout);
  return JSON.parse(r.stdout);
}

const server = { SLIDEV_SPOT_URL: "https://spot.example.com", SLIDEV_SPOT_TOKEN: token };

describe("command line", () => {
  it("prints the help on stdout", () => {
    for (const flag of ["--help", "-h"]) {
      const r = cliRun([flag]);
      assert.equal(r.status, 0);
      assert.match(r.stdout, /^Usage: slidev-spot publish <dir>/);
      assert.match(r.stdout, /--prebuilt <dist>/);
      assert.match(r.stdout, /slidev-spot search \[<words>\.\.\.\] \[--tag <tag>\]/);
      assert.match(r.stdout, /slidev-spot delete <deck> \[--yes\] \[options\]/);
      assert.match(r.stdout, /-y, --yes +delete: delete without asking/);
      assert.match(r.stdout, /without a terminal, or with --json, it asks nothing and needs --yes/);
      // An agent learns from the help alone that its OAuth token works.
      assert.match(r.stdout, /--token <token> +an API token from the Settings screen, or an OAuth access token of the server\n +issued without resource or for <url>\/api/);
      assert.equal(r.stderr, "");
    }
    assert.match(cliRun(["publish", "--help"]).stdout, /^Usage:/);
    const help = cliRun(["help"]);
    assert.equal(help.status, 0);
    assert.match(help.stdout, /^Usage: slidev-spot publish <dir>/);
  });

  it("prints the help as one JSON object with --json", () => {
    const r = cliRun(["publish", "--help", "--json"]);
    assert.equal(r.status, 0);
    assert.match((jsonOf(r) as { help?: string }).help ?? "", /^Usage: slidev-spot publish <dir>/);
  });

  it("asks for --name when the directory has no name", () => {
    const r = cliRun(["publish", "/"], server);
    assert.equal(r.status, 2);
    assert.match(r.stderr, /pass --name/);
    // With a name it gets as far as looking for slides.md.
    const named = cliRun(["publish", "/", "--name", "root", "--json"], server);
    assert.equal(named.status, 1);
    assert.equal(jsonOf(named).error?.code, "missing_slides");
  });

  it("exits 2 with one line on a bad command line", () => {
    const cases: [string[], RegExp][] = [
      [[], /no command given/],
      [["deploy", "."], /unknown command; the commands are publish, search and delete/],
      [["publish", ".", "--yes"], /publish takes no --yes/],
      [["delete"], /delete needs the deck/],
      [["delete", "q4"], /the deck is neither a deck id/],
      [["publish"], /needs the deck's directory/],
      [["publish", "a", "b"], /too many arguments/],
      [["publish", ".", "--bogus"], /unknown option --bogus/],
      [["publish", ".", "--url"], /--url needs a value/],
      [["publish", ".", "--json=yes"], /--json takes no value/],
      [["search", "x", "--tag"], /--tag needs a value/],
      [["search", "x", "--name", "n"], /search takes no --name/],
    ];
    for (const [args, message] of cases) {
      const r = cliRun(args, server);
      assert.equal(r.status, 2, args.join(" "));
      assert.equal(r.stdout, "", args.join(" "));
      assert.equal(lines(r.stderr).length, 1, r.stderr);
      assert.match(r.stderr, /^slidev-spot: /);
      assert.match(r.stderr, message);
    }
  });

  it("refuses delete without --yes when stdin is not a terminal, before any request", () => {
    // Nothing listens on port 9: any request would fail as unreachable.
    const env = { SLIDEV_SPOT_URL: "http://127.0.0.1:9", SLIDEV_SPOT_TOKEN: token };
    const r = cliRun(["delete", "0123456789abcdef"], env);
    assert.equal(r.status, 2);
    assert.equal(r.stdout, "");
    assert.deepEqual(lines(r.stderr), [
      "slidev-spot: delete asks before deleting, and it cannot ask here (no terminal, or --json): pass --yes to delete without asking",
    ]);
    const j = cliRun(["delete", "https://spot.example.com/decks/0123456789abcdef", "--json"], env);
    assert.equal(j.status, 2);
    assert.equal(jsonOf(j).error?.code, "usage");
    // With --yes it does send the request.
    const yes = cliRun(["delete", "0123456789abcdef", "--yes", "--json"], env);
    assert.equal(yes.status, 1);
    assert.equal(jsonOf(yes).error?.code, "unreachable");
  });

  it("reports usage errors as JSON with --json", () => {
    const r = cliRun(["publish", "--json"], server);
    assert.equal(r.status, 2);
    assert.equal(jsonOf(r).error?.code, "usage");
    const missing = cliRun(["publish", ".", "--url", "--json"], server);
    assert.equal(missing.status, 2);
    assert.match(jsonOf(missing).error?.message ?? "", /--url needs a value/);
  });

  it("names the missing URL", () => {
    const envs: Record<string, string>[] = [{ SLIDEV_SPOT_TOKEN: token }, { SLIDEV_SPOT_URL: " ", SLIDEV_SPOT_TOKEN: token }];
    for (const env of envs) {
      const r = cliRun(["publish", "."], env);
      assert.equal(r.status, 2);
      assert.equal(r.stdout, "");
      assert.deepEqual(lines(r.stderr), ["slidev-spot: no server URL: pass --url or set SLIDEV_SPOT_URL"]);
    }
    const r = cliRun(["publish", ".", "--json"], { SLIDEV_SPOT_TOKEN: token });
    assert.equal(r.status, 2);
    assert.equal(jsonOf(r).error?.code, "missing_url");
  });

  it("names the missing token", () => {
    const r = cliRun(["publish", "."], { SLIDEV_SPOT_URL: "https://spot.example.com" });
    assert.equal(r.status, 2);
    assert.equal(r.stdout, "");
    assert.equal(lines(r.stderr).length, 1);
    assert.match(r.stderr, /no token: pass --token or set SLIDEV_SPOT_TOKEN/);
    assert.match(r.stderr, /or an OAuth access token issued without resource or for https:\/\/spot\.example\.com\/api\)$/m);
    const j = cliRun(["publish", ".", "--json", "--url", "https://spot.example.com"]);
    assert.equal(j.status, 2);
    assert.equal(jsonOf(j).error?.code, "missing_token");
  });

  it("refuses a URL that is not http or https, exit 2", () => {
    for (const url of ["spot.example.com", "ftp://spot.example.com", "javascript:alert(1)"]) {
      const r = cliRun(["publish", ".", "--url", url, "--json"], server);
      assert.equal(r.status, 2, url);
      assert.equal(jsonOf(r).error?.code, "invalid_url");
    }
  });

  it("looks for slides.md in the deck's directory before anything else", () => {
    const parent = realpathSync(mkdtempSync(join(tmpdir(), "slidev-spot-cli-")));
    mkdirSync(join(parent, "q4-pitch"));
    const r = cliRun(["publish", "q4-pitch"], server, parent);
    assert.equal(r.status, 1);
    assert.equal(r.stdout, "");
    assert.deepEqual(lines(r.stderr), [
      `slidev-spot: ${join(parent, "q4-pitch")} has no slides.md: pass the directory of the Slidev deck`,
    ]);
  });

  it("never prints the token", () => {
    const runs = [
      cliRun(["publish", "."], server),
      cliRun(["publish", ".", "--json"], server),
      cliRun(["publish", ".", "--token", token]),
      cliRun(["publish", ".", "--tokn=" + token], server),
      cliRun(["publish", ".", "--tokn", token], server),
      cliRun(["publish", ".", token], server),
      cliRun([token], server),
      cliRun(["publish", ".", "--url", token], server),
      cliRun(["publish", ".", "--name", token, "--json"], server),
      cliRun(["publish", ".", "--url", token, "--token", token]),
      cliRun(["publish", ".", "--url", "https://x.example.com/" + token, "--token", token]),
      cliRun(["publish", ".", "--url", token]),
      cliRun(["publish", ".", "--url", "https://x.example.com/?t=" + token, "--json"]),
      cliRun(["publish", ".", "--url", "https://spot.example.com", "--token", token], { LANG: "ja_JP.UTF-8" }),
      cliRun(["delete", token], server),
      cliRun(["delete", token, "--yes", "--json"], server),
      cliRun(["delete", "0123456789abcdef", token], server),
      cliRun(["delete", "https://spot.example.com/decks/0123456789abcdef?t=" + token], server),
      cliRun(["delete", "0123456789abcdef", "--token", token]),
      cliRun(["delete", "0123456789abcdef", "--url", token, "--yes"], server),
      cliRun(["delete", "0123456789abcdef", "--yes=" + token], server),
      cliRun(["delete", "0123456789abcdef", "--url", "http://127.0.0.1:9/" + token, "--token", token, "--yes"]),
      cliRun(["delete", token], { ...server, LANG: "ja_JP.UTF-8" }),
    ];
    for (const r of runs) {
      assert.notEqual(r.stdout + r.stderr, "");
      assert.ok(!(r.stdout + r.stderr).includes(token), r.stdout + r.stderr);
    }
  });
});

describe("language", () => {
  const ja = /^slidev-spot: 置き先の URL がありません/;
  const en = /^slidev-spot: no server URL/;
  const cases: [Record<string, string>, RegExp][] = [
    [{ LANG: "ja_JP.UTF-8" }, ja],
    [{ LANG: "ja" }, ja],
    [{ LANG: "en_US.UTF-8" }, en],
    [{ LANG: "C" }, en],
    [{ LC_ALL: "en_US.UTF-8", LANG: "ja_JP.UTF-8" }, en],
    [{ LC_ALL: "ja_JP.UTF-8", LANG: "en_US.UTF-8" }, ja],
    [{ LC_MESSAGES: "ja_JP.UTF-8", LANG: "en_US.UTF-8" }, ja],
    [{ LC_ALL: "", LC_MESSAGES: "", LANG: "ja_JP.UTF-8" }, ja],
    [{ LC_ALL: "", LC_MESSAGES: "en_US.UTF-8", LANG: "ja_JP.UTF-8" }, en],
  ];
  for (const [env, want] of cases) {
    it(`follows ${JSON.stringify(env)}`, () => {
      const r = cliRun(["publish", "."], { ...env, SLIDEV_SPOT_TOKEN: token });
      assert.equal(r.status, 2);
      assert.match(r.stderr, want);
    });
  }

  it("prints the help in Japanese", () => {
    const help = cliRun(["--help"], { LANG: "ja_JP.UTF-8" }).stdout;
    assert.match(help, /^使い方: slidev-spot publish <dir>/);
    assert.match(help, /OAuth の access token/);
    assert.match(help, /slidev-spot delete <deck> \[--yes\] \[options\]/);
    assert.match(help, /-y, --yes +delete: 確かめずに消す/);
  });

  it("keeps the JSON codes in Japanese", () => {
    const r = cliRun(["publish", ".", "--json"], { LANG: "ja_JP.UTF-8", SLIDEV_SPOT_TOKEN: token });
    const body = jsonOf(r);
    assert.equal(body.error?.code, "missing_url");
    assert.match(body.error?.message ?? "", /置き先の URL がありません/);
  });
});

describe("resolvePublish", () => {
  const t = translator("en");
  const base = { kind: "publish", dir: "deck" } as const;

  it("takes flags over the environment", () => {
    const env = { SLIDEV_SPOT_URL: "https://env.example.com/", SLIDEV_SPOT_TOKEN: "env-token" };
    assert.deepEqual(resolvePublish(base, env, "/work", t), {
      dir: "/work/deck",
      url: "https://env.example.com",
      token: "env-token",
      name: "deck",
    });
    const flags = { ...base, url: "https://flag.example.com", token: "flag-token", name: "n", prebuilt: "deck/dist" };
    assert.deepEqual(resolvePublish(flags, env, "/work", t), {
      dir: "/work/deck",
      url: "https://flag.example.com",
      token: "flag-token",
      name: "n",
      prebuilt: "/work/deck/dist",
    });
  });

  it("falls back to the environment when a flag is empty", () => {
    const env = { SLIDEV_SPOT_URL: "https://env.example.com", SLIDEV_SPOT_TOKEN: "env-token" };
    const r = resolvePublish({ ...base, url: "", token: " ", name: "" }, env, "/work", t);
    assert.equal(r.url, "https://env.example.com");
    assert.equal(r.token, "env-token");
    assert.equal(r.name, "deck");
    assert.equal(resolvePublish({ ...base, prebuilt: "" }, env, "/work", t).prebuilt, undefined);
    assert.equal(resolvePublish({ ...base, prebuilt: " dist " }, env, "/work", t).prebuilt, "/work/ dist ");
  });
});
