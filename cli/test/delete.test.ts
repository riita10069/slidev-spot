import assert from "node:assert/strict";
import { createServer, type IncomingHttpHeaders } from "node:http";
import type { AddressInfo } from "node:net";
import { after, before, describe, it } from "node:test";
import { translator } from "../src/i18n.js";
import { deckIdOf, run, type Prompt } from "../src/run.js";

const token = "ssp_delete-test-token";
const id = "0123456789abcdef";

interface Received {
  method: string;
  url: string;
  headers: IncomingHttpHeaders;
}

interface Reply {
  status: number;
  body?: unknown;
  headers?: Record<string, string>;
}

// The answers by method; a method with none answers 500.
let replies: Record<string, Reply> = {};
const received: Received[] = [];
const server = createServer((req, res) => {
  received.push({ method: req.method ?? "", url: req.url ?? "", headers: req.headers });
  const reply = replies[req.method ?? ""] ?? { status: 500, body: { error: { code: "internal" } } };
  res.writeHead(reply.status, { "content-type": "application/json", ...reply.headers });
  res.end(reply.body === undefined ? "" : typeof reply.body === "string" ? reply.body : JSON.stringify(reply.body));
});
let base = "";
before(async () => {
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
after(() => new Promise<void>((resolve) => server.close(() => resolve())));

const mine = { status: 200, body: { id, name: "q4", title: "Q4 の提案", owner: true, url: `http://spot.example.com/decks/${id}` } };
const theirs = { status: 200, body: { ...mine.body, owner: false } };
const missing = { status: 404, body: { error: { code: "not_found", message: "Not found." } } };
const deleted = { status: 204 };

interface Output {
  status: number;
  stdout: string;
  stderr: string;
  // The questions asked, in order.
  asked: string[];
}

// Runs the CLI in process. answers: what the terminal answers, one per
// question (undefined = end of input); null for no terminal.
async function cli(args: string[], answers: (string | undefined)[] | null = null, env: Record<string, string> = {}): Promise<Output> {
  let stdout = "";
  let stderr = "";
  const asked: string[] = [];
  received.length = 0;
  const prompt: Prompt = {
    interactive: answers !== null,
    async ask(question) {
      asked.push(question);
      return answers?.shift();
    },
  };
  const status = await run(args, {
    env: { LANG: "C", SLIDEV_SPOT_URL: base, SLIDEV_SPOT_TOKEN: token, ...env },
    cwd: process.cwd(),
    stdout: { write: (s: string) => (stdout += s) },
    stderr: { write: (s: string) => (stderr += s) },
    prompt,
  });
  return { status, stdout, stderr, asked };
}

function methods(): string[] {
  return received.map((r) => `${r.method} ${r.url}`);
}

describe("delete", () => {
  it("takes the deck's id or the address of its page", () => {
    const t = translator("en");
    for (const arg of [
      id,
      `https://spot.example.com/decks/${id}`,
      `https://spot.example.com/decks/${id}/`,
      `http://spot.example.com:8080/spot/decks/${id}`,
      `HTTPS://Spot.Example.com/a/b/decks/${id}`,
    ]) {
      assert.equal(deckIdOf(arg, t), id, arg);
    }
    for (const arg of [
      "0123456789ABCDEF",
      "0123456789abcde",
      "0123456789abcdef0",
      ` ${id}`,
      "q4",
      `https://spot.example.com/decks/${id}?x=1`,
      `https://spot.example.com/decks/${id}#top`,
      `https://spot.example.com/decks/${id}/versions/2`,
      `https://spot.example.com/${id}`,
      `ftp://spot.example.com/decks/${id}`,
      `spot.example.com/decks/${id}`,
      `/decks/${id}`,
      "https://",
    ]) {
      assert.throws(() => deckIdOf(arg, t), { code: "usage" }, arg);
    }
  });

  it("deletes with --yes or -y: one DELETE, nothing asked", async () => {
    for (const yes of ["--yes", "-y"]) {
      for (const deck of [id, `https://spot.example.com/decks/${id}/`]) {
        replies = { DELETE: deleted };
        const r = await cli(["delete", deck, yes]);
        assert.equal(r.status, 0, r.stderr);
        assert.deepEqual(methods(), [`DELETE /api/decks/${id}`]);
        assert.equal(received[0]?.headers.authorization, `Bearer ${token}`);
        assert.deepEqual(r.asked, []);
        assert.equal(r.stdout, `${id}\n`);
        assert.equal(r.stderr, `slidev-spot: deleted the deck ${id} with all its versions, share links and views\n`);
      }
    }
    // --yes on a terminal does not ask either; a 200 is a success too.
    replies = { DELETE: { status: 200, body: {} } };
    const r = await cli(["delete", "--yes", id], ["n"]);
    assert.equal(r.status, 0, r.stderr);
    assert.deepEqual(r.asked, []);
    assert.deepEqual(methods(), [`DELETE /api/decks/${id}`]);
  });

  it("sends the request under --url's path, whatever host the page's address names", async () => {
    replies = { DELETE: deleted };
    const r = await cli(["delete", `https://elsewhere.example.com/decks/${id}`, "--yes", "--url", `${base}/spot/`, "--token", "ssp_flag"], null, {
      SLIDEV_SPOT_URL: "http://127.0.0.1:9",
    });
    assert.equal(r.status, 0, r.stderr);
    assert.deepEqual(methods(), [`DELETE /spot/api/decks/${id}`]);
    assert.equal(received[0]?.headers.authorization, "Bearer ssp_flag");
  });

  it("prints {id, deleted} with --json and nothing on stderr", async () => {
    replies = { DELETE: deleted };
    const r = await cli(["delete", id, "--yes", "--json"]);
    assert.equal(r.status, 0);
    assert.equal(r.stderr, "");
    assert.equal(r.stdout, `{"id":"${id}","deleted":true}\n`);
  });

  it("asks on a terminal, naming the deck, and deletes on y or yes", async () => {
    for (const answer of ["y", "Y", " yes ", "YES"]) {
      replies = { GET: mine, DELETE: deleted };
      const r = await cli(["delete", id], [answer]);
      assert.equal(r.status, 0, r.stderr);
      assert.deepEqual(methods(), [`GET /api/decks/${id}`, `DELETE /api/decks/${id}`]);
      assert.deepEqual(r.asked, [
        `slidev-spot: delete "Q4 の提案" (${id}) with all its versions, share links and views? This cannot be undone. [y/N] `,
      ]);
      assert.equal(r.stdout, `${id}\n`);
    }
  });

  it("deletes nothing on any other answer or the end of the input", async () => {
    for (const answer of ["n", "", "no", "yy", "ok", undefined]) {
      replies = { GET: mine, DELETE: deleted };
      const r = await cli(["delete", id], [answer]);
      assert.equal(r.status, 1, String(answer));
      assert.deepEqual(methods(), [`GET /api/decks/${id}`], String(answer));
      assert.equal(r.asked.length, 1);
      assert.equal(r.stdout, "");
      assert.equal(r.stderr, `slidev-spot: nothing was deleted: ${id} is deleted only on the answer y\n`);
    }
  });

  it("refuses to go on without --yes when it cannot ask, before any request", async () => {
    replies = { GET: mine, DELETE: deleted };
    const cases: [string[], (string | undefined)[] | null][] = [
      [["delete", id], null],
      [["delete", id, "--json"], null],
      // --json promises nothing of the CLI's own on stderr, so no question.
      [["delete", id, "--json"], ["y"]],
    ];
    for (const [args, answers] of cases) {
      const r = await cli(args, answers);
      assert.equal(r.status, 2, args.join(" "));
      assert.equal(received.length, 0);
      assert.deepEqual(r.asked, []);
      if (args.includes("--json")) {
        assert.equal(r.stderr, "");
        const err = JSON.parse(r.stdout).error;
        assert.equal(err.code, "usage");
        assert.match(err.message, /pass --yes/);
      } else {
        assert.equal(r.stdout, "");
        assert.match(r.stderr, /^slidev-spot: delete asks before deleting, and it cannot ask here \(no terminal, or --json\): pass --yes[^\n]*\n$/);
      }
    }
    // A prompt that is not interactive is the same as none.
    let stderr = "";
    const status = await run(["delete", id], {
      env: { LANG: "C", SLIDEV_SPOT_URL: base, SLIDEV_SPOT_TOKEN: token },
      cwd: process.cwd(),
      stdout: { write: () => true },
      stderr: { write: (s: string) => (stderr += s) },
    });
    assert.equal(status, 2);
    assert.match(stderr, /pass --yes/);
    assert.equal(received.length, 0);
  });

  it("refuses a bad command line before any request, without echoing it", async () => {
    const cases: [string[], RegExp][] = [
      [["delete"], /^slidev-spot: delete needs the deck: slidev-spot delete <deck>/],
      [["delete", ""], /^slidev-spot: delete needs the deck/],
      [["delete", id, id], /^slidev-spot: too many arguments; delete takes one deck/],
      [["delete", token], /^slidev-spot: the deck is neither a deck id/],
      [["delete", `https://spot.example.com/decks/${id}?t=${token}`, "--yes"], /^slidev-spot: the deck is neither a deck id/],
      [["delete", id, "--name", "x"], /^slidev-spot: delete takes no --name/],
      [["delete", id, "--tag", "x"], /^slidev-spot: delete takes no --tag/],
      [["delete", id, "--yes=1"], /^slidev-spot: --yes takes no value/],
      [["publish", ".", "--yes"], /^slidev-spot: publish takes no --yes/],
      [["search", "-y"], /^slidev-spot: search takes no -y/],
    ];
    for (const [args, message] of cases) {
      const r = await cli(args, ["y"]);
      assert.equal(r.status, 2, args.join(" "));
      assert.equal(r.stdout, "");
      assert.match(r.stderr, message);
      assert.ok(!r.stderr.includes(token), r.stderr);
      assert.equal(received.length, 0, args.join(" "));
      const j = await cli([...args, "--json"]);
      assert.equal(JSON.parse(j.stdout).error.code, "usage");
    }
  });

  it("answers a deck that is not the caller's exactly as a missing one", async () => {
    const notFound = `slidev-spot: ${base} has no deck ${id} of yours: check the id or the address (only a deck's owner can delete it)\n`;
    // On a terminal the lookup answers: the deck is someone else's, or there
    // is none. Nothing is asked and no DELETE is sent.
    const looked: Output[] = [];
    for (const get of [theirs, missing]) {
      replies = { GET: get, DELETE: deleted };
      const r = await cli(["delete", id], ["y"]);
      assert.equal(r.status, 1);
      assert.deepEqual(r.asked, []);
      assert.deepEqual(methods(), [`GET /api/decks/${id}`]);
      looked.push(r);
    }
    // With --yes the server's DELETE answers 404 for both.
    replies = { DELETE: missing };
    const text = await cli(["delete", id, "--yes"]);
    const json = await cli(["delete", id, "--yes", "--json"]);
    for (const r of [...looked, text]) {
      assert.deepEqual([r.status, r.stdout, r.stderr], [1, "", notFound]);
    }
    assert.equal(json.status, 1);
    assert.equal(json.stderr, "");
    assert.equal(json.stdout, JSON.stringify({ error: { code: "not_found", message: notFound.slice("slidev-spot: ".length, -1) } }) + "\n");
  });

  it("says what the server's errors mean, in one line without the token", async () => {
    const cases: [number, string, RegExp][] = [
      [401, "invalid_token", /refused the token/],
      [401, "unauthenticated", /refused the token/],
      [403, "forbidden", new RegExp(`refused to delete ${id} with this token: deleting needs a personal API token from ${base}/settings`)],
      [500, "internal", new RegExp(`failed while deleting ${id}`)],
      [409, "conflict", new RegExp(`refused to delete ${id} with HTTP 409 \\(conflict\\)`)],
    ];
    for (const [status, code, message] of cases) {
      replies = { DELETE: { status, body: { error: { code, message: `server's own words ${token}` } } } };
      const r = await cli(["delete", id, "--yes"]);
      assert.equal(r.status, 1, code);
      assert.equal(r.stdout, "");
      assert.match(r.stderr, /^slidev-spot: [^\n]*\n$/);
      assert.match(r.stderr, message);
      assert.ok(!r.stderr.includes(token));
      const j = await cli(["delete", id, "--yes", "--json"]);
      assert.equal(j.stderr, "");
      assert.equal(JSON.parse(j.stdout).error.code, code);
      // The lookup on a terminal says the same.
      replies = { GET: { status, body: { error: { code } } } };
      const asked = await cli(["delete", id], ["y"]);
      assert.equal(asked.stderr, r.stderr, code);
      assert.deepEqual(methods(), [`GET /api/decks/${id}`]);
    }
  });

  it("calls anything else an unexpected response", async () => {
    const answers: Reply[] = [
      { status: 404, body: "not found" },
      { status: 302, body: "", headers: { location: "http://elsewhere.example.com/" } },
      { status: 201 },
      { status: 500, body: "<html>" },
    ];
    for (const one of answers) {
      replies = { DELETE: one };
      const r = await cli(["delete", id, "--yes", "--json"]);
      assert.equal(r.status, 1, JSON.stringify(one));
      assert.equal(JSON.parse(r.stdout).error.code, "unexpected_response", JSON.stringify(one));
      // A redirect is not followed.
      assert.equal(received.length, 1);
    }
    for (const get of [{ status: 200, body: "<html>" }, { status: 200, body: { title: "x" } }, { status: 200, body: { title: 1, owner: true } }]) {
      replies = { GET: get, DELETE: deleted };
      const r = await cli(["delete", id], ["y"]);
      assert.equal(r.status, 1);
      assert.match(r.stderr, /which is not what a slidev-spot server answers/);
      assert.deepEqual(r.asked, []);
      assert.deepEqual(methods(), [`GET /api/decks/${id}`]);
    }
  });

  it("says the server cannot be reached", async () => {
    const r = await cli(["delete", id, "--yes", "--json"], null, { SLIDEV_SPOT_URL: "http://127.0.0.1:9" });
    assert.equal(r.status, 1);
    assert.equal(JSON.parse(r.stdout).error.code, "unreachable");
  });

  it("never shows a token, not even one in the deck's title", async () => {
    replies = { GET: { status: 200, body: { ...mine.body, title: `leaked ${token} and ssp_other` } }, DELETE: deleted };
    const runs = [
      await cli(["delete", id], ["n"]),
      await cli(["delete", id, "--token", "ssp_flagtoken"], ["y"], { SLIDEV_SPOT_TOKEN: "" }),
      await cli(["delete", id, "--yes", "--url", `${base}/${token}`]),
      await cli(["delete", token, "--yes"]),
      await cli(["delete", id, token, "--yes"]),
      await cli(["delete", "--yes"], null, { LANG: "ja_JP.UTF-8" }),
    ];
    for (const r of runs) {
      const all = r.stdout + r.stderr + r.asked.join("");
      assert.notEqual(r.stdout + r.stderr, "");
      assert.ok(!all.includes(token) && !all.includes("ssp_"), all);
    }
    assert.match(runs[0]?.asked[0] ?? "", /^slidev-spot: delete "leaked \*\*\* and \*\*\*"/);
  });

  it("speaks Japanese under a Japanese locale", async () => {
    const ja = { LANG: "ja_JP.UTF-8" };
    replies = { GET: mine, DELETE: deleted };
    let r = await cli(["delete", id], ["y"], ja);
    assert.equal(r.status, 0, r.stderr);
    assert.deepEqual(r.asked, [`slidev-spot: 「Q4 の提案」(${id}) を、すべての版、共有リンク、閲覧の記録ごと消しますか。元には戻せません。[y/N] `]);
    assert.equal(r.stderr, `slidev-spot: 資料 ${id} を、すべての版、共有リンク、閲覧の記録ごと消しました\n`);
    r = await cli(["delete", id], ["n"], ja);
    assert.equal(r.stderr, `slidev-spot: 何も消していません。${id} を消すのは y と答えたときだけです\n`);
    r = await cli(["delete", id], null, ja);
    assert.match(r.stderr, /^slidev-spot: delete は消す前に確かめますが、ここでは聞けません/);
    replies = { DELETE: missing };
    r = await cli(["delete", id, "--yes"], null, ja);
    assert.equal(r.stderr, `slidev-spot: ${base} に、あなたの資料 ${id} はありません。id かアドレスを確かめてください (資料を消せるのは持ち主だけです)\n`);
    replies = { DELETE: { status: 403, body: { error: { code: "forbidden" } } } };
    r = await cli(["delete", id, "--yes"], null, ja);
    assert.match(r.stderr, /自分の API トークンが要ります/);
    r = await cli(["delete", "q4"], null, ja);
    assert.match(r.stderr, /^slidev-spot: 資料の id \(0-9 と a-f の 16 文字\) でも/);
  });
});
