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

const deck = { id: "d1", name: "q4", title: "Q4 pitch", url: "https://spot.example.com/decks/d1" };

describe("output", () => {
  it("prints the deck URL in text mode", () => {
    const s = streams();
    printPublished(s, false, deck);
    assert.equal(s.out, "https://spot.example.com/decks/d1\n");
    assert.equal(s.err, "");
  });

  it("prints exactly {id,name,title,url} with --json", () => {
    const s = streams();
    printPublished(s, true, { ...deck, extra: "x" } as typeof deck);
    assert.equal(s.out.split("\n").length, 2);
    assert.deepEqual(JSON.parse(s.out), deck);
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
