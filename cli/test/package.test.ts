import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, it } from "node:test";

// The CLI ships only as the server's /cli/slidev-spot.tgz, never on npm:
// `private` makes npm refuse to publish it, and nothing asks for a public,
// provenance-signed publish.
const manifest = JSON.parse(readFileSync(new URL("../../package.json", import.meta.url), "utf8")) as Record<string, unknown>;

describe("package.json", () => {
  it("cannot be published to npm", () => {
    assert.equal(manifest.name, "slidev-spot");
    assert.equal(manifest.private, true);
    assert.equal("publishConfig" in manifest, false);
  });
});
