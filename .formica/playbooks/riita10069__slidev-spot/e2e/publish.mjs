#!/usr/bin/env node
// playbook の資料を一つ、決めた利用者として上げる。CLI (#27) ができる前から、一覧、検索、tag、権限を資料のある状態で確かめる。
//   node publish.mjs <本体の URL> <利用者> <資料のディレクトリ> [資料の名前]
// 利用者が rig の ADMIN_USERNAME なら password で名乗る。それ以外は twin の IdP の sub (u-aiko、u-ben、u-chika) として SSO で名乗る。
// 資料のディレクトリは unpack-decks.sh が $DECKS に展開したもの (slides.md と dist/)。名を省くと、ディレクトリの名を資料の名にする。
// 名乗った session の cookie と本体の Origin を付けて POST /api/decks に multipart で送り、本体の答えの JSON を標準出力に書く。
// 同じ利用者が同じ名で上げ直すと、資料の中身を置き換える (200)。
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { basename, join, resolve } from "node:path";

const [base, user, dirArg, nameArg] = process.argv.slice(2);
if (base === undefined || user === undefined || dirArg === undefined) {
  process.stderr.write("usage: publish.mjs <base url> <admin username or twin sub> <deck dir> [deck name]\n");
  process.exit(2);
}
const origin = new URL(base).origin;
const dir = resolve(process.env.DECKS ?? ".", dirArg);
const name = nameArg ?? basename(dir);

// origin ごとに cookie を持つ。本体と twin の IdP の cookie を取り違えない。
const jars = new Map();
const jar = (url) => jars.get(new URL(url).origin) ?? jars.set(new URL(url).origin, new Map()).get(new URL(url).origin);
async function go(url, init = {}) {
  const cookies = [...jar(url)].map(([k, v]) => `${k}=${v}`).join("; ");
  const response = await fetch(url, { ...init, redirect: "manual", headers: { ...(init.headers ?? {}), ...(cookies === "" ? {} : { cookie: cookies }) } });
  for (const c of response.headers.getSetCookie?.() ?? []) {
    const [pair] = c.split(";");
    const at = pair.indexOf("=");
    jar(url).set(pair.slice(0, at).trim(), pair.slice(at + 1).trim());
  }
  return response;
}

const admin = process.env.ADMIN_USERNAME ?? "admin";
if (user === admin) {
  const signed = await go(new URL("/api/session", base).toString(), {
    method: "POST",
    headers: { "content-type": "application/json", origin },
    body: JSON.stringify({ username: admin, password: process.env.ADMIN_PASSWORD ?? "" }),
  });
  if (!signed.ok) throw new Error(`password sign-in as ${admin} answered ${signed.status}: ${(await signed.text()).slice(0, 200)}`);
} else {
  // 本体の SSO を始め、twin の IdP の authorize に名乗る人を渡し、本体の callback まで歩く。
  let url = new URL("/auth/oidc/start", base).toString();
  let back = false;
  for (let hop = 0; hop < 15 && !back; hop++) {
    const next = new URL(url);
    if (next.origin !== origin && next.pathname === "/authorize") next.searchParams.set("login_hint", user);
    const response = await go(next.toString());
    const location = response.headers.get("location");
    if (location === null) {
      if (next.origin === origin && response.ok) back = true;
      else throw new Error(`SSO as ${user} stuck at ${next.pathname} (${response.status}): ${(await response.text()).slice(0, 200)}`);
      break;
    }
    const target = new URL(location, next);
    if (target.origin === origin && !target.pathname.startsWith("/auth/")) back = true;
    url = target.toString();
  }
  if (!back) throw new Error(`SSO as ${user} did not come back to ${origin}`);
}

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
process.stdout.write(`${published.status} ${text}\n`);
