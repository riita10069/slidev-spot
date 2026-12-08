import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { PassThrough } from "node:stream";
import { askOn } from "../src/prompt.js";

function streams() {
  const input = new PassThrough();
  const output = new PassThrough();
  let written = "";
  output.on("data", (chunk: Buffer) => (written += chunk.toString()));
  return { input, output, written: () => written };
}

describe("askOn", () => {
  it("writes the question on output and resolves to the answer", async () => {
    const s = streams();
    const answer = askOn(s.input, s.output, "delete? [y/N] ");
    s.input.write("y\n");
    assert.equal(await answer, "y");
    assert.equal(s.written(), "delete? [y/N] ");
    // The input is let go: a second line is not read.
    assert.equal(s.input.listenerCount("data"), 0);
  });

  it("resolves to undefined at the end of the input, ending the line", async () => {
    const s = streams();
    const answer = askOn(s.input, s.output, "delete? [y/N] ");
    s.input.end();
    assert.equal(await answer, undefined);
    assert.equal(s.written(), "delete? [y/N] \n");
  });

  it("resolves to undefined on an interrupt, ending the line", async () => {
    const s = streams();
    // Ctrl-C is read as an interrupt only from a terminal.
    const input = Object.assign(s.input, { isTTY: true, setRawMode: () => input });
    const output = Object.assign(s.output, { isTTY: true, columns: 80 });
    const answer = askOn(input, output, "delete? [y/N] ");
    input.write("\x03");
    assert.equal(await answer, undefined);
    assert.match(s.written(), /delete\? \[y\/N\] [^]*\n$/);
  });
});
