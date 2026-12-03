import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { en, ja, pickLang, translator } from "../src/i18n.js";

function placeholders(message: string): string[] {
  return [...message.matchAll(/\{(\w+)\}/g)].map((m) => m[1] ?? "").sort();
}

describe("messages", () => {
  it("has the same keys in English and Japanese", () => {
    assert.deepEqual(Object.keys(ja).sort(), Object.keys(en).sort());
  });

  it("has the same placeholders in both languages", () => {
    for (const key of Object.keys(en) as (keyof typeof en)[]) {
      assert.deepEqual(placeholders(ja[key]), placeholders(en[key]), key);
    }
  });

  it("never takes the token as a placeholder", () => {
    for (const message of [...Object.values(en), ...Object.values(ja)]) {
      assert.ok(!placeholders(message).some((p) => /token/i.test(p)), message);
    }
  });

  it("fills placeholders", () => {
    assert.equal(translator("en")("unknown_option", { option: "--x" }), "unknown option --x (see slidev-spot --help)");
    assert.match(translator("ja")("unknown_option", { option: "--x" }), /^--x という option/);
  });
});

describe("pickLang", () => {
  it("takes the first non-empty of LC_ALL, LC_MESSAGES and LANG", () => {
    assert.equal(pickLang({ LC_ALL: "ja_JP.UTF-8", LC_MESSAGES: "en_US", LANG: "en_US" }), "ja");
    assert.equal(pickLang({ LC_ALL: "", LC_MESSAGES: "ja_JP", LANG: "en_US" }), "ja");
    assert.equal(pickLang({ LC_MESSAGES: "en_US", LANG: "ja_JP" }), "en");
    assert.equal(pickLang({ LANG: "ja" }), "ja");
    assert.equal(pickLang({ LANG: "C.UTF-8" }), "en");
    assert.equal(pickLang({ LANG: "fr_FR.UTF-8" }), "en");
  });

  it("falls back to Intl when none is set", () => {
    const intl = Intl.DateTimeFormat().resolvedOptions().locale.toLowerCase().startsWith("ja") ? "ja" : "en";
    assert.equal(pickLang({}), intl);
    assert.equal(pickLang({ LC_ALL: "", LANG: "" }), intl);
  });
});
