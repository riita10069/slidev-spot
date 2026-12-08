#!/usr/bin/env node
// 本体が KPI に数える操作の数 (operation_counts の表) を、操作の種類と入口ごとに読む。数は週ごとの行なので、週をまたいで足す。
//   node count.mjs show <種類> <入口>          今の数を `COUNT <種類> <入口> <数>` と出す
//   node count.mjs save <種類> <入口>          今の数を $FORMICA_SCENARIO に残す
//   node count.mjs delta <種類> <入口> <差>    残した数からの増え方が <差> なら exit 0、違えば exit 1
// 種類は internal/usage の publish_new、publish_version、open、search、visibility、restore、delete。入口は screen、cli、mcp。
// #79 の SC-004 は、CLI で消すと delete の cli の数がちょうど一つ増え、断られた消し方では増えないことを確かめる。
import { DatabaseSync } from "node:sqlite";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const [mode, kind, entry, want] = process.argv.slice(2);
if (!["show", "save", "delta"].includes(mode ?? "") || kind === undefined || entry === undefined || (mode === "delta" && want === undefined)) {
  process.stderr.write("usage: count.mjs show|save|delta <kind> <entry> [difference]\n");
  process.exit(2);
}
if (process.env.DATA_DIR === undefined) {
  process.stderr.write("count probe: DATA_DIR is not set; the rig's launch sets it\n");
  process.exit(2);
}
const db = new DatabaseSync(join(process.env.DATA_DIR, "slidev-spot.db"), { readOnly: true });
db.exec("PRAGMA busy_timeout = 10000");
const now = Number(db.prepare("SELECT COALESCE(SUM(count), 0) AS n FROM operation_counts WHERE kind = ? AND entry = ?").get(kind, entry).n);
db.close();
const file = () => {
  if (process.env.FORMICA_SCENARIO === undefined) {
    process.stderr.write("count probe: save and delta need $FORMICA_SCENARIO, which formica sets for a scenario's steps\n");
    process.exit(2);
  }
  return join(process.env.FORMICA_SCENARIO, `count-${kind}-${entry}`);
};
if (mode === "show") console.log(`COUNT ${kind} ${entry} ${now}`);
if (mode === "save") {
  writeFileSync(file(), String(now));
  console.log(`COUNT ${kind} ${entry} ${now} saved`);
}
if (mode === "delta") {
  let before;
  try {
    before = Number(readFileSync(file(), "utf8"));
  } catch {
    process.stderr.write(`count probe: no saved count for ${kind} ${entry}; run count save first\n`);
    process.exit(97);
  }
  const delta = now - before;
  console.log(`DELTA ${kind} ${entry} ${delta} (from ${before} to ${now})`);
  process.exit(delta === Number(want) ? 0 : 1);
}
