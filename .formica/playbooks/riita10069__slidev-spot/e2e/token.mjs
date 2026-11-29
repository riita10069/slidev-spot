#!/usr/bin/env node
// slidev-spot の OAuth で、twin の IdP の利用者として access token を取る。MCP の client と同じ流れを、人の手を使わずに歩く。
//   node token.mjs <本体の URL> <利用者の sub>
// 本体が OAuth の metadata をまだ出していなければ (#7 より前)、本体のバイナリで rig の ADMIN_USERNAME の個人の API token を作る (#4)。
// 本体の /.well-known/oauth-authorization-server を読み、client を動的に登録し、PKCE の authorization code を取る。本体が IdP に
// 送り返したら、twin の IdP の authorize に login_hint を付けて名乗る。cookie は自分で持ち回る。token を標準出力に書く。
import { execFileSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";

const [base, user] = process.argv.slice(2);
if (base === undefined || user === undefined) {
  process.stderr.write("usage: token.mjs <base url> <user sub>\n");
  process.exit(2);
}
const jar = new Map();
const cookieHeader = () => [...jar].map(([k, v]) => `${k}=${v}`).join("; ");
async function go(url, init = {}) {
  const response = await fetch(url, { ...init, redirect: "manual", headers: { ...(init.headers ?? {}), cookie: cookieHeader() } });
  for (const c of response.headers.getSetCookie?.() ?? []) {
    const [pair] = c.split(";");
    const at = pair.indexOf("=");
    jar.set(pair.slice(0, at).trim(), pair.slice(at + 1).trim());
  }
  return response;
}
const metadata = await fetch(new URL("/.well-known/oauth-authorization-server", base)).catch(() => undefined);
if (metadata === undefined || !metadata.ok) {
  const admin = process.env.ADMIN_USERNAME ?? "admin";
  if (user !== admin) process.stderr.write(`token.mjs: the product has no OAuth yet, so the token is ${admin}'s, not ${user}'s\n`);
  const token = execFileSync("bin/slidev-spot", ["token", "create", "--user", admin, "--name", "formica-playbook"], { encoding: "utf8", env: process.env }).trim().split("\n").at(-1);
  process.stdout.write(`${token}\n`);
  process.exit(0);
}
const meta = await metadata.json();
const redirect = "http://127.0.0.1:9/callback";
const registered = await (await fetch(meta.registration_endpoint, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ client_name: "formica-playbook", redirect_uris: [redirect], grant_types: ["authorization_code"], token_endpoint_auth_method: "none" }) })).json();
const verifier = randomBytes(32).toString("base64url");
const challenge = createHash("sha256").update(verifier).digest("base64url");
const start = new URL(meta.authorization_endpoint);
for (const [k, v] of Object.entries({ response_type: "code", client_id: registered.client_id, redirect_uri: redirect, code_challenge: challenge, code_challenge_method: "S256", state: "s", scope: "decks" })) start.searchParams.set(k, v);
let url = start.toString();
let code;
for (let hop = 0; hop < 15 && code === undefined; hop++) {
  const next = new URL(url);
  // twin の IdP の authorize に来たら、名乗る人を渡す。
  if (next.pathname === "/authorize" && next.origin !== new URL(base).origin) next.searchParams.set("login_hint", user);
  const response = await go(next.toString());
  const location = response.headers.get("location");
  if (location === null) {
    // 本体が同意の画面を出したら、その form を送る。
    const html = await response.text();
    const form = /<form[^>]*action="([^"]+)"[^>]*>([\s\S]*?)<\/form>/.exec(html);
    if (form === null) throw new Error(`stuck at ${next} (${response.status})`);
    const fields = new URLSearchParams([...form[2].matchAll(/<input[^>]*name="([^"]+)"[^>]*value="([^"]*)"/g)].map((m) => [m[1], m[2]]));
    const posted = await go(new URL(form[1], next).toString(), { method: "POST", headers: { "content-type": "application/x-www-form-urlencoded" }, body: fields.toString() });
    url = new URL(posted.headers.get("location") ?? next, next).toString();
    continue;
  }
  const target = new URL(location, next);
  if (target.toString().startsWith(redirect)) code = target.searchParams.get("code");
  else url = target.toString();
}
if (code === undefined || code === null) throw new Error("the OAuth flow did not reach the callback");
const token = await (await fetch(meta.token_endpoint, { method: "POST", headers: { "content-type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ grant_type: "authorization_code", code, redirect_uri: redirect, client_id: registered.client_id, code_verifier: verifier }).toString() })).json();
if (typeof token.access_token !== "string") throw new Error(`no access token: ${JSON.stringify(token).slice(0, 200)}`);
process.stdout.write(`${token.access_token}\n`);
