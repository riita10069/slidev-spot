#!/usr/bin/env node
// 前の step の probe が $FORMICA_SCENARIO に残した値を引数に入れ、コマンドを走らせて、出力を確かめる。formica は scenario ごとに
// 空の $FORMICA_SCENARIO を exec の probe に渡す。#79 と #95 の QA は、上げたばかりの資料をその id で消すことも、消したあとに
// 出力に無いことも、二つの run の答えが同じことも、step に書けなかった。
//   node vars.mjs <コマンド> [引数...]
// 引数の @{名前.項目} は $FORMICA_SCENARIO/名前.json の項目に、@{名前} は $FORMICA_SCENARIO/名前 の中身に置き換える。publish の
// probe は deck.json を残すので、@{deck.id}、@{deck.url}、@{deck.title}、@{deck.name} が使える。
// 次の形の引数はコマンドに渡さず、この script が受ける。どれも @{...} を先に置き換える。
//   @has=<文>     出力 (標準出力と標準エラー) に <文> が無ければ落とす
//   @lacks=<文>   出力に <文> があれば落とす
//   @mask=<文>    出力の <文> を <masked> に替えてから、@save と @same に使う。id のように run ごとに違う所を伏せる
//   @save=<名>    exit と出力を $FORMICA_SCENARIO/run-<名>.json に残す
//   @same=<名>    exit と出力が、@save=<名> で残した run と一字も違わなければ通し、違えば違いを出して落とす
//   @record=<名>  出力の中の JSON (最初の { から最後の } まで) を $FORMICA_SCENARIO/<名>.json に残す。as の答えの url を残すのに使う
// 確かめが一つでも落ちれば exit 1。落ちなければコマンドの exit をそのまま返す。値が無ければ何も走らせず exit 97。
import { spawnSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const [command, ...rest] = process.argv.slice(2);
if (command === undefined) {
  process.stderr.write("usage: vars.mjs <command> [args...]\n");
  process.exit(2);
}
const dir = process.env.FORMICA_SCENARIO;
const need = (what) => {
  if (dir === undefined || dir === "") throw new Error(`${what} needs $FORMICA_SCENARIO, which formica sets for a scenario's steps`);
  return dir;
};
const plain = (name) => {
  if (!/^[A-Za-z0-9_-]+$/.test(name)) throw new Error(`${name} is not a name of letters, digits, _ and -`);
  return name;
};
function value(ref) {
  const [name, ...path] = ref.split(".");
  plain(name);
  if (path.length === 0) return readFileSync(join(need(`@{${ref}}`), name), "utf8").trim();
  let v = JSON.parse(readFileSync(join(need(`@{${ref}}`), `${name}.json`), "utf8"));
  for (const key of path) v = v?.[key];
  if (v === undefined || v === null || typeof v === "object") throw new Error(`@{${ref}} has no value in ${name}.json`);
  return String(v);
}
const fill = (a) => a.replace(/@\{([^}]+)\}/g, (_m, ref) => value(ref));
const args = [];
const checks = { has: [], lacks: [], mask: [], save: [], same: [], record: [] };
try {
  for (const raw of rest) {
    const m = /^@(has|lacks|mask|save|same|record)=([\s\S]*)$/.exec(raw);
    if (m === null) args.push(fill(raw));
    else checks[m[1]].push(["save", "same", "record"].includes(m[1]) ? plain(fill(m[2])) : fill(m[2]));
  }
} catch (error) {
  process.stderr.write(`vars: ${error.message}; run the step that records it first\n`);
  process.exit(97);
}
const run = spawnSync(command, args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024, stdio: ["inherit", "pipe", "pipe"] });
if (run.error !== undefined) {
  process.stderr.write(`vars: ${command}: ${run.error.message}\n`);
  process.exit(127);
}
process.stdout.write(run.stdout);
process.stderr.write(run.stderr);
const output = run.stdout + run.stderr;
const exit = run.status ?? 1;
const failed = [];
for (const text of checks.has) if (!output.includes(text)) failed.push(`the output does not contain ${JSON.stringify(text)}`);
for (const text of checks.lacks) if (output.includes(text)) failed.push(`the output contains ${JSON.stringify(text)}`);
let masked = output;
for (const text of checks.mask) if (text !== "") masked = masked.split(text).join("<masked>");
try {
  for (const name of checks.save) writeFileSync(join(need("@save"), `run-${name}.json`), JSON.stringify({ exit, output: masked }));
  for (const name of checks.same) {
    let saved;
    try {
      saved = JSON.parse(readFileSync(join(need("@same"), `run-${name}.json`), "utf8"));
    } catch {
      process.stderr.write(`vars: no run saved as ${name}; run the step with @save=${name} first\n`);
      process.exit(97);
    }
    if (saved.exit !== exit) failed.push(`exit ${exit} differs from the saved run ${name}'s exit ${saved.exit}`);
    if (saved.output !== masked) failed.push(`the output differs from the saved run ${name}:\n--- ${name}\n${saved.output}\n--- this run\n${masked}`);
  }
  for (const name of checks.record) {
    const from = output.indexOf("{");
    const to = output.lastIndexOf("}");
    const json = from < 0 || to < from ? undefined : output.slice(from, to + 1);
    try {
      JSON.parse(json ?? "");
    } catch {
      failed.push(`the output has no JSON object to record as ${name}`);
      continue;
    }
    writeFileSync(join(need("@record"), `${name}.json`), json);
  }
} catch (error) {
  process.stderr.write(`vars: ${error.message}\n`);
  process.exit(97);
}
if (failed.length > 0) {
  process.stderr.write(failed.map((f) => `vars: ${f}\n`).join(""));
  process.exit(1);
}
process.exit(exit);
