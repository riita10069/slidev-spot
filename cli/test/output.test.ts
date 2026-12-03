import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { CliError, printError, printPublished, type Streams } from "../src/output.js";

function streams(): Streams & { out: string; err: string } {
  const s = {
    out: "",
    err: "",
    stdout: { write: (c: string) => (s.out += c) },
    stderr: { write: (c: string) => (s.err += c) },
  };
  return s;
}

const deck = { id: "d1", name: "q4", title: "Q4 pitch", url: "https://spot.example.com/decks/d1", created: true, version: 1 };

describe("output", () => {
  it("prints the deck URL in text mode, after the note in one line on stderr", () => {
    const s = streams();
    printPublished(s, false, deck, "published\n  Q4 pitch");
    assert.equal(s.out, "https://spot.example.com/decks/d1\n");
    assert.equal(s.err, "slidev-spot: published Q4 pitch\n");
  });

  it("prints exactly {id,name,title,url,created,version} with --json, and no note", () => {
    const s = streams();
    for (const [created, version] of [[true, 1], [false, 7]] as const) {
      s.out = "";
      printPublished(s, true, { ...deck, created, version, extra: "x" } as typeof deck, "a note");
      assert.equal(s.out.split("\n").length, 2);
      assert.deepEqual(JSON.parse(s.out), { ...deck, created, version });
    }
    assert.equal(s.err, "");
  });

  it("prints an error as one line on stderr", () => {
    const s = streams();
    printError(s, false, new CliError("x", "first\nsecond", 1));
    assert.equal(s.err, "slidev-spot: first second\n");
    assert.equal(s.out, "");
  });

  it("prints an error as one JSON object with --json", () => {
    const s = streams();
    printError(s, true, new CliError("missing_url", "no URL", 2));
    assert.deepEqual(JSON.parse(s.out), { error: { code: "missing_url", message: "no URL" } });
    assert.equal(s.err, "");
  });
});
