// Upgrade walk helper. node walk.mjs <seed|check|after-delete> <state.json>
// Talks to BASE as ADMIN_USERNAME (session.mjs) and prints what it sees.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { session } from "../../../.formica/playbooks/riita10069__slidev-spot/e2e/session.mjs";

const [mode, statePath] = process.argv.slice(2);
const base = process.env.BASE ?? "http://127.0.0.1:3000";
const PB = new URL("../../../.formica/playbooks/riita10069__slidev-spot/e2e/", import.meta.url).pathname;
const { origin, go, signIn } = session(base);
const api = (p) => new URL(p, base).toString();
const sha = (b) => createHash("sha256").update(b).digest("hex").slice(0, 16);
const log = (...a) => console.log(...a);

async function json(method, path, body, headers = {}) {
  const r = await go(api(path), { method, headers: { origin, ...(body ? { "content-type": "application/json" } : {}), ...headers }, ...(body ? { body: JSON.stringify(body) } : {}) });
  const t = await r.text();
  let j; try { j = JSON.parse(t); } catch { j = t; }
  return { status: r.status, body: j };
}

// Opens a frame URL (decks origin) and returns status + sha of the page.
async function frame(url) {
  const r = await fetch(url, { redirect: "manual" });
  const b = Buffer.from(await r.arrayBuffer());
  return { status: r.status, sha: sha(b), bytes: b.length };
}

async function view(viewKey) {
  const r = await fetch(api("/api/views"), { method: "POST", headers: { origin, "content-type": "application/json" }, body: JSON.stringify({ key: viewKey }) });
  return r.status;
}

async function openDeck(id) {
  const d = await json("GET", `/api/decks/${id}`);
  if (d.status !== 200) { log(`GET /api/decks/${id} -> ${d.status} ${JSON.stringify(d.body)}`); return { status: d.status }; }
  const f = await frame(d.body.frameUrl);
  const v = await view(d.body.viewKey);
  log(`GET /api/decks/${id} -> 200 title=${JSON.stringify(d.body.title)} version=${d.body.version}; frame ${new URL(d.body.frameUrl).origin} -> ${f.status} (${f.bytes} bytes, sha256 ${f.sha}); POST /api/views -> ${v}`);
  return { status: 200, frame: f };
}

async function openShared(url) {
  const token = new URL(url).pathname.split("/").pop();
  const r = await fetch(api(`/api/shared/${token}`)); // no cookies: signed out
  const t = await r.text();
  if (r.status !== 200) { log(`signed out GET /api/shared/<token> -> ${r.status} ${t}`); return { status: r.status }; }
  const j = JSON.parse(t);
  const f = await frame(j.frameUrl);
  const v = await view(j.viewKey);
  log(`signed out GET /api/shared/<token> -> 200 title=${JSON.stringify(j.title)}; frame -> ${f.status} (sha256 ${f.sha}); POST /api/views -> ${v}`);
  return { status: 200, frame: f };
}

async function summary(ids) {
  const list = await json("GET", "/api/decks");
  const decks = list.body.decks ?? list.body;
  log(`GET /api/decks -> ${list.status}, ${decks.length} decks: ${decks.map((d) => `${d.id} ${d.name ?? ""} v${d.version}`).join(", ")}`);
  const out = {};
  for (const id of ids) {
    const vs = await json("GET", `/api/decks/${id}/versions`);
    const st = await json("GET", `/api/decks/${id}/stats`);
    const versions = vs.status === 200 ? (vs.body.versions ?? vs.body).map((v) => v.version ?? v.n) : vs.status;
    log(`  ${id}: versions ${JSON.stringify(versions)}; stats -> ${st.status} total=${st.body.total}`);
    out[id] = { versions, total: st.body.total };
  }
  return out;
}

await signIn(process.env.ADMIN_USERNAME ?? "admin");
log(`signed in as ${process.env.ADMIN_USERNAME ?? "admin"} at ${base}`);

if (mode === "seed") {
  const pub = (dir) => {
    const raw = execFileSync("node", [PB + "publish.mjs", base, "admin", dir], { env: process.env }).toString();
    const out = JSON.parse(raw.slice(raw.indexOf(" ") + 1));
    log(`publish.mjs ${dir} -> ${raw.split(" ")[0]} id=${out.id} version=${out.version}`);
    return out.id;
  };
  const sales = pub("sales-pitch");
  pub("sales-pitch");
  const design = pub("design-review");
  const links = {};
  for (const id of [sales, design]) {
    const l = await json("POST", `/api/decks/${id}/links`, {});
    log(`POST /api/decks/${id}/links -> ${l.status} id=${l.body.id} expiresAt=${l.body.expiresAt}`);
    links[id] = l.body.url;
  }
  const frames = {};
  for (const id of [sales, design]) frames[id] = (await openDeck(id)).frame.sha;
  for (const id of [sales, design]) await openShared(links[id]);
  const before = await summary([sales, design]);
  writeFileSync(statePath, JSON.stringify({ sales, design, links, frames, before }, null, 1));
  log(`state written to ${statePath}`);
} else if (mode === "check") {
  const s = JSON.parse(readFileSync(statePath));
  const now = await summary([s.sales, s.design]);
  for (const id of [s.sales, s.design]) {
    log(`  ${id}: versions same as 0.2.0: ${JSON.stringify(now[id].versions) === JSON.stringify(s.before[id].versions)}; total same as 0.2.0 (${s.before[id].total}): ${now[id].total === s.before[id].total}`);
  }
  for (const id of [s.sales, s.design]) {
    const o = await openDeck(id);
    log(`  frame page same bytes as under 0.2.0: ${o.frame?.sha === s.frames[id]}`);
  }
  for (const id of [s.sales, s.design]) await openShared(s.links[id]);
  const after = await summary([s.sales, s.design]);
  for (const id of [s.sales, s.design]) log(`  ${id}: total ${s.before[id].total} -> ${after[id].total} after 2 more opens`);
} else if (mode === "after-delete") {
  const s = JSON.parse(readFileSync(statePath));
  const gone = process.argv[4];
  const kept = gone === s.sales ? s.design : s.sales;
  log(`deleted ${gone}, kept ${kept}`);
  await openDeck(gone);
  const rnd = await json("GET", `/api/decks/0123456789abcdef`);
  log(`GET /api/decks/0123456789abcdef (never existed) -> ${rnd.status} ${JSON.stringify(rnd.body)}`);
  await openShared(s.links[gone]);
  await openDeck(kept);
  await openShared(s.links[kept]);
  await summary([kept]);
} else {
  console.error("usage: walk.mjs <seed|check|after-delete> <state.json> [deleted id]");
  process.exit(2);
}
