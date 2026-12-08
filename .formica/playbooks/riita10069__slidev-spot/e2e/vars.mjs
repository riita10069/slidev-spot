#!/usr/bin/env node
// 前の step の probe が $FORMICA_SCENARIO に残した値を、引数に入れてからコマンドを走らせる。formica は scenario ごとに空の
// $FORMICA_SCENARIO を exec の probe に渡す。publish の probe はそこに上げた資料の答えを deck.json として残し、count の probe は
// 数を残す。#79 の QA は、上げたばかりの資料をその id で消す step を書けなかった。
//   node vars.mjs <コマンド> [引数...]
// 引数の中の @{名前.項目} を $FORMICA_SCENARIO/名前.json の項目に、@{名前} を $FORMICA_SCENARIO/名前 の中身に置き換える。
// 置き換える値が無ければ、何も走らせずに exit 97 で終わる。コマンドの出力と exit はそのまま返す。
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const [command, ...rest] = process.argv.slice(2);
if (command === undefined) {
  process.stderr.write("usage: vars.mjs <command> [args...]\n");
  process.exit(2);
}
const dir = process.env.FORMICA_SCENARIO;
function value(ref) {
  if (dir === undefined || dir === "") throw new Error(`@{${ref}} needs $FORMICA_SCENARIO, which formica sets for a scenario's steps`);
  const [name, ...path] = ref.split(".");
  if (!/^[A-Za-z0-9_-]+$/.test(name)) throw new Error(`@{${ref}} names no value`);
  if (path.length === 0) return readFileSync(join(dir, name), "utf8").trim();
  let v = JSON.parse(readFileSync(join(dir, `${name}.json`), "utf8"));
  for (const key of path) v = v?.[key];
  if (v === undefined || v === null || typeof v === "object") throw new Error(`@{${ref}} has no value in ${name}.json`);
  return String(v);
}
let args;
try {
  args = rest.map((a) => a.replace(/@\{([^}]+)\}/g, (_m, ref) => value(ref)));
} catch (error) {
  process.stderr.write(`vars: ${error.message}; run the step that records it first\n`);
  process.exit(97);
}
const run = spawnSync(command, args, { stdio: "inherit" });
if (run.error !== undefined) {
  process.stderr.write(`vars: ${command}: ${run.error.message}\n`);
  process.exit(127);
}
process.exit(run.status ?? 1);
