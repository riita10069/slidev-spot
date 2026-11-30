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
      assert.equal(r.stderr, "");
    }
    assert.match(cliRun(["publish", "--help"]).stdout, /^Usage:/);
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
    assert.match(cliRun(["publish", "/", "--name", "root"], server).stderr, /publish root to/);
  });

  it("exits 2 with one line on a bad command line", () => {
    const cases: [string[], RegExp][] = [
      [[], /no command given/],
      [["deploy", "."], /unknown command/],
      [["publish"], /needs the deck's directory/],
      [["publish", "a", "b"], /too many arguments/],
      [["publish", ".", "--bogus"], /unknown option --bogus/],
      [["publish", ".", "--url"], /--url needs a value/],
      [["publish", ".", "--json=yes"], /--json takes no value/],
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
    const j = cliRun(["publish", ".", "--json", "--url", "https://spot.example.com"]);
    assert.equal(j.status, 2);
    assert.equal(jsonOf(j).error?.code, "missing_token");
  });

  it("takes --url over SLIDEV_SPOT_URL and trims the trailing slash", () => {
    const flag = cliRun(["publish", ".", "--url", "https://flag.example.com/"], {
      ...server,
      SLIDEV_SPOT_URL: "https://env.example.com",
    });
    assert.match(flag.stderr, / to https:\/\/flag\.example\.com yet/);
    assert.doesNotMatch(flag.stderr, /env\.example\.com/);
    const env = cliRun(["publish", "."], { ...server, SLIDEV_SPOT_URL: "https://env.example.com//" });
    assert.match(env.stderr, / to https:\/\/env\.example\.com yet/);
  });

  it("takes the token from --token when the environment has none", () => {
    const r = cliRun(["publish", ".", "--token", token, "--url", "https://spot.example.com"]);
    assert.equal(r.status, 1);
    assert.match(r.stderr, /not available/);
  });

  it("names the deck after its directory unless --name says otherwise", () => {
    const parent = realpathSync(mkdtempSync(join(tmpdir(), "slidev-spot-cli-")));
    const deck = join(parent, "q4-pitch");
    mkdirSync(deck);
    assert.match(cliRun(["publish", "."], server, deck).stderr, /publish q4-pitch to/);
    assert.match(cliRun(["publish", "q4-pitch/"], server, parent).stderr, /publish q4-pitch to/);
    assert.match(cliRun(["publish", ".", "--name", "sales"], server, deck).stderr, /publish sales to/);
  });

  it("says publishing is not available yet, exit 1", () => {
    const r = cliRun(["publish", "."], server);
    assert.equal(r.status, 1);
    assert.equal(r.stdout, "");
    assert.equal(lines(r.stderr).length, 1);
    const j = cliRun(["publish", ".", "--json"], server);
    assert.equal(j.status, 1);
    const body = jsonOf(j);
    assert.equal(body.error?.code, "not_available");
    assert.match(body.error?.message ?? "", /not available/);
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
    assert.match(cliRun(["--help"], { LANG: "ja_JP.UTF-8" }).stdout, /^使い方: slidev-spot publish <dir>/);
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
