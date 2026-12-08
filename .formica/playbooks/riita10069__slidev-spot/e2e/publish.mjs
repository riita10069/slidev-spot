#!/usr/bin/env node
// playbook の資料を一つ、決めた利用者として上げる。CLI (#27) ができる前から、一覧、検索、tag、権限を資料のある状態で確かめる。
//   node publish.mjs <本体の URL> <利用者> <資料のディレクトリ> [資料の名前]
// 利用者の名乗り方は session.mjs。資料のディレクトリは unpack-decks.sh が $DECKS に展開したもの (slides.md と dist/)。名を省くと、
// ディレクトリの名を資料の名にする。名乗った session の cookie と本体の Origin を付けて POST /api/decks に multipart で送り、
// 本体の答えの JSON を標準出力に書く。同じ利用者が同じ名で上げ直すと、資料の中身を置き換える (200)。
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { basename, join, resolve } from "node:path";
import { session } from "./session.mjs";

const [base, user, dirArg, nameArg] = process.argv.slice(2);
if (base === undefined || user === undefined || dirArg === undefined) {
  process.stderr.write("usage: publish.mjs <base url> <admin username or twin sub> <deck dir> [deck name]\n");
  process.exit(2);
}
const dir = resolve(process.env.DECKS ?? ".", dirArg);
const name = nameArg ?? basename(dir);
const { origin, go, signIn } = session(base);
await signIn(user);

const slides = readFileSync(join(dir, "slides.md"));
// dist は gzip の tar で送る。本体は SPA をそのまま資料の origin に置く。
const dist = execFileSync("tar", ["-czf", "-", "-C", join(dir, "dist"), "."], { maxBuffer: 256 * 1024 * 1024 });
const form = new FormData();
form.set("name", name);
form.set("slides", new Blob([slides], { type: "text/markdown" }), "slides.md");
form.set("dist", new Blob([dist], { type: "application/gzip" }), "dist.tgz");
const published = await go(new URL("/api/decks", base).toString(), { method: "POST", headers: { origin }, body: form });
const text = await published.text();
if (published.status !== 200 && published.status !== 201) {
  process.stderr.write(`publish of ${name} as ${user} answered ${published.status}: ${text.slice(0, 400)}\n`);
  process.exit(1);
}
// 後の step が @{deck.id} で使えるよう、答えを $FORMICA_SCENARIO に残す (e2e/vars.mjs)。名ごとの deck-<名>.json にも残し、
// 二つ上げる scenario でも前の資料を指せるようにする。
if (process.env.FORMICA_SCENARIO !== undefined && process.env.FORMICA_SCENARIO !== "") {
  writeFileSync(join(process.env.FORMICA_SCENARIO, "deck.json"), text);
  if (/^[A-Za-z0-9_-]+$/.test(name)) writeFileSync(join(process.env.FORMICA_SCENARIO, `deck-${name}.json`), text);
}
process.stdout.write(`${published.status} ${text}\n`);
