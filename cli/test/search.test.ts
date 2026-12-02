import assert from "node:assert/strict";
import { createServer, type IncomingHttpHeaders } from "node:http";
import type { AddressInfo } from "node:net";
import { after, before, describe, it } from "node:test";
import { run } from "../src/run.js";

const token = "ssp_search-test-token";

interface Received {
  method: string;
  url: string;
  headers: IncomingHttpHeaders;
}

let reply: { status: number; body: unknown; headers?: Record<string, string> } = { status: 200, body: { decks: [] } };
const received: Received[] = [];
const server = createServer((req, res) => {
  received.push({ method: req.method ?? "", url: req.url ?? "", headers: req.headers });
  res.writeHead(reply.status, { "content-type": "application/json", ...reply.headers });
  res.end(typeof reply.body === "string" ? reply.body : JSON.stringify(reply.body));
});
let base = "";
before(async () => {
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
after(() => new Promise<void>((resolve) => server.close(() => resolve())));

interface Output {
  status: number;
  stdout: string;
  stderr: string;
}

async function cli(args: string[], env: Record<string, string> = {}): Promise<Output> {
  let stdout = "";
  let stderr = "";
  received.length = 0;
  const status = await run(args, {
    env: { LANG: "C", SLIDEV_SPOT_URL: base, SLIDEV_SPOT_TOKEN: token, ...env },
    cwd: process.cwd(),
    stdout: { write: (s: string) => (stdout += s) },
    stderr: { write: (s: string) => (stderr += s) },
  });
  return { status, stdout, stderr };
}

const lumen = {
  id: "d1",
  name: "lumen",
  title: "Lumen Analytics — 導入のご提案",
  tags: ["sales", "営業"],
  url: "http://spot.example.com/decks/d1",
  updatedAt: "2026-12-01T00:00:00Z",
  snippet: "…Lumen の導入で\n月次の集計が",
};
const untagged = { id: "d2", name: "untagged", title: "Untagged", tags: [], url: "http://spot.example.com/decks/d2", updatedAt: "2026-11-01T00:00:00Z" };

describe("search", () => {
  it("sends the words and the tag with the token and prints each deck", async () => {
    reply = { status: 200, body: { decks: [lumen, untagged] } };
    const r = await cli(["search", "導入", "Lumen", "--tag", "sales"]);
    assert.equal(r.status, 0, r.stderr);
    assert.equal(r.stderr, "");
    assert.equal(received.length, 1);
    assert.equal(received[0]?.method, "GET");
    assert.equal(received[0]?.headers.authorization, `Bearer ${token}`);
    const url = new URL(received[0]?.url ?? "", base);
    assert.equal(url.pathname, "/api/decks");
    assert.equal(url.searchParams.get("q"), "導入 Lumen");
    assert.equal(url.searchParams.get("tag"), "sales");
    assert.equal(
      r.stdout,
      "Lumen Analytics — 導入のご提案 [sales, 営業]\n  http://spot.example.com/decks/d1\n  …Lumen の導入で\n  月次の集計が\n\n" +
        "Untagged\n  http://spot.example.com/decks/d2\n",
    );
  });

  it("prints the decks as one JSON object with --json", async () => {
    reply = { status: 200, body: { decks: [lumen, untagged] } };
    const r = await cli(["search", "導入", "--json"]);
    assert.equal(r.status, 0);
    assert.equal(r.stderr, "");
    assert.equal(r.stdout.split("\n").length, 2, r.stdout);
    const { updatedAt: _a, ...one } = lumen;
    const { updatedAt: _b, ...two } = untagged;
    assert.deepEqual(JSON.parse(r.stdout), { decks: [one, two] });
  });

  it("lists every deck with no words and no tag; none found is not a failure", async () => {
    reply = { status: 200, body: { decks: [] } };
    let r = await cli(["search"]);
    assert.deepEqual(r, { status: 0, stdout: "", stderr: "slidev-spot: no decks yet\n" });
    assert.equal(received[0]?.url, "/api/decks");
    r = await cli(["search", "  ", "--tag", " "]);
    assert.equal(received[0]?.url, "/api/decks");
    r = await cli(["search", "nothing"]);
    assert.deepEqual(r, { status: 0, stdout: "", stderr: "slidev-spot: no decks match\n" });
    r = await cli(["search", "nothing"], { LANG: "ja_JP.UTF-8" });
    assert.equal(r.stderr, "slidev-spot: 一致する資料はありません\n");
    r = await cli(["search", "nothing", "--json"]);
    assert.deepEqual(r, { status: 0, stdout: '{"decks":[]}\n', stderr: "" });
  });

  it("takes --url and --token over the environment, under the URL's path", async () => {
    reply = { status: 200, body: { decks: [] } };
    const r = await cli(["search", "x", "--url", `${base}/spot/`, "--token", "ssp_flag"], { SLIDEV_SPOT_URL: "http://127.0.0.1:9", SLIDEV_SPOT_TOKEN: "ssp_env" });
    assert.equal(r.status, 0, r.stderr);
    assert.equal(received[0]?.url, "/spot/api/decks?q=x");
    assert.equal(received[0]?.headers.authorization, "Bearer ssp_flag");
  });

  it("says what the server's errors mean, in one line without the token", async () => {
    const cases: [number, string, RegExp][] = [
      [401, "invalid_token", /refused the token/],
      [400, "invalid_request", /could not run this search: use fewer or shorter words/],
      [500, "internal", /failed while searching/],
      [409, "conflict", /refused the search with HTTP 409 \(conflict\)/],
    ];
    for (const [status, code, message] of cases) {
      reply = { status, body: { error: { code, message: "server's own words" } } };
      const r = await cli(["search", "x"]);
      assert.equal(r.status, 1, code);
      assert.equal(r.stdout, "");
      assert.match(r.stderr, /^slidev-spot: [^\n]*\n$/);
      assert.match(r.stderr, message);
      assert.ok(!r.stderr.includes(token));
      const j = await cli(["search", "x", "--json"]);
      assert.equal(j.stderr, "");
      assert.equal(JSON.parse(j.stdout).error.code, code);
    }
  });

  it("calls anything else an unexpected response", async () => {
    const replies: (typeof reply)[] = [
      { status: 200, body: "<html>" },
      { status: 200, body: { decks: [lumen, null] } },
      { status: 200, body: { decks: [{ ...lumen, tags: "sales" }] } },
      { status: 200, body: { error: { code: "internal" } } },
      { status: 302, body: "", headers: { location: "http://elsewhere.example.com/" } },
      { status: 404, body: "not found" },
    ];
    for (const one of replies) {
      reply = one;
      const r = await cli(["search", "--json"]);
      assert.equal(r.status, 1, JSON.stringify(one));
      assert.equal(JSON.parse(r.stdout).error.code, "unexpected_response", JSON.stringify(one));
      // A redirect is not followed.
      assert.equal(received.length, 1, JSON.stringify(one));
    }
  });

  it("says the server cannot be reached", async () => {
    const r = await cli(["search", "--json"], { SLIDEV_SPOT_URL: "http://127.0.0.1:9" });
    assert.equal(r.status, 1);
    assert.equal(JSON.parse(r.stdout).error.code, "unreachable");
  });

  it("masks a token the server echoes back", async () => {
    reply = { status: 200, body: { decks: [{ ...lumen, title: `leaked ${token}`, snippet: `also ssp_other` }] } };
    const r = await cli(["search"]);
    assert.equal(r.status, 0);
    assert.ok(!r.stdout.includes(token) && !r.stdout.includes("ssp_"), r.stdout);
  });

  it("refuses the other command's options before any request", async () => {
    const cases: [string[], RegExp][] = [
      [["search", "--prebuilt", "dist"], /^slidev-spot: search takes no --prebuilt/],
      [["search", "--name", "x"], /^slidev-spot: search takes no --name/],
      [["publish", ".", "--tag", "sales"], /^slidev-spot: publish takes no --tag/],
    ];
    for (const [args, message] of cases) {
      const r = await cli(args);
      assert.equal(r.status, 2, args.join(" "));
      assert.match(r.stderr, message);
    }
    assert.equal(received.length, 0);
  });
});
