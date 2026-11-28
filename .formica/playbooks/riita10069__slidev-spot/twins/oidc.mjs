#!/usr/bin/env node
// OIDC の IdP の twin。本物の IdP の代わりに、slidev-spot の SSO を sandbox の中で端から端まで確かめる。依存は使わない。
// discovery、authorize、token、jwks、userinfo だけを答える。authorize の画面で利用者を選ぶと、その人の groups を claim に入れた
// RS256 の id_token を出す。利用者は data/oidc-users.json から読む。
//   PORT (既定 4180)、ISSUER (既定 http://127.0.0.1:4180)、OIDC_USERS (利用者の JSON のパス)
import { createServer } from "node:http";
import { createHash, generateKeyPairSync, randomBytes, createSign } from "node:crypto";
import { readFileSync } from "node:fs";

const port = Number(process.env.PORT_OIDC ?? process.env.PORT ?? 4180);
const issuer = (process.env.ISSUER ?? `http://127.0.0.1:${port}`).replace(/\/$/, "");
const users = JSON.parse(readFileSync(process.env.OIDC_USERS ?? new URL("../data/oidc-users.json", import.meta.url), "utf8"));
const { privateKey, publicKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
const jwk = { ...publicKey.export({ format: "jwk" }), kid: "twin", alg: "RS256", use: "sig" };
const codes = new Map();
const b64 = (v) => Buffer.from(typeof v === "string" ? v : JSON.stringify(v)).toString("base64url");

function sign(claims) {
  const head = b64({ alg: "RS256", typ: "JWT", kid: "twin" });
  const body = b64(claims);
  const s = createSign("RSA-SHA256");
  s.update(`${head}.${body}`);
  return `${head}.${body}.${s.sign(privateKey).toString("base64url")}`;
}

const json = (res, status, body) => res.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" }).end(JSON.stringify(body));

createServer((req, res) => {
  const url = new URL(req.url ?? "/", issuer);
  if (url.pathname === "/healthz") return res.end("ok");
  if (url.pathname === "/.well-known/openid-configuration") {
    return json(res, 200, {
      issuer, authorization_endpoint: `${issuer}/authorize`, token_endpoint: `${issuer}/token`, jwks_uri: `${issuer}/jwks`,
      userinfo_endpoint: `${issuer}/userinfo`, response_types_supported: ["code"], subject_types_supported: ["public"],
      id_token_signing_alg_values_supported: ["RS256"], scopes_supported: ["openid", "profile", "email", "groups"],
      code_challenge_methods_supported: ["S256"], grant_types_supported: ["authorization_code"],
    });
  }
  if (url.pathname === "/jwks") return json(res, 200, { keys: [jwk] });
  if (url.pathname === "/authorize") {
    const login = url.searchParams.get("login_hint") ?? url.searchParams.get("user");
    if (login === null) {
      // 人が選ぶ画面。ボタンの文字は利用者の名前で、browser の probe が押せる。
      const keep = [...url.searchParams].map(([k, v]) => `<input type="hidden" name="${k}" value="${v.replace(/"/g, "&quot;")}">`).join("");
      const buttons = users.map((u) => `<button name="user" value="${u.sub}">Sign in as ${u.name}</button>`).join("<br>");
      return res.writeHead(200, { "content-type": "text/html; charset=utf-8" }).end(`<!doctype html><title>Twin IdP</title><h1>Twin IdP</h1><form action="/authorize">${keep}${buttons}</form>`);
    }
    const user = users.find((u) => u.sub === login || u.email === login);
    if (user === undefined) return json(res, 400, { error: "unknown_user" });
    const code = randomBytes(16).toString("hex");
    codes.set(code, { user, nonce: url.searchParams.get("nonce"), challenge: url.searchParams.get("code_challenge"), client: url.searchParams.get("client_id") });
    const back = new URL(url.searchParams.get("redirect_uri"));
    back.searchParams.set("code", code);
    if (url.searchParams.get("state") !== null) back.searchParams.set("state", url.searchParams.get("state"));
    return res.writeHead(302, { location: back.toString() }).end();
  }
  if (url.pathname === "/token" && req.method === "POST") {
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      const form = new URLSearchParams(body);
      const grant = codes.get(form.get("code") ?? "");
      codes.delete(form.get("code") ?? "");
      if (grant === undefined) return json(res, 400, { error: "invalid_grant" });
      const verifier = form.get("code_verifier");
      if (grant.challenge !== null && (verifier === null || createHash("sha256").update(verifier).digest("base64url") !== grant.challenge)) return json(res, 400, { error: "invalid_grant" });
      const now = Math.floor(Date.now() / 1000);
      const { user } = grant;
      const claims = { iss: issuer, sub: user.sub, aud: grant.client ?? form.get("client_id"), iat: now, exp: now + 600, email: user.email, name: user.name, groups: user.groups, ...(grant.nonce === null ? {} : { nonce: grant.nonce }) };
      const access = `twin-${randomBytes(12).toString("hex")}`;
      codes.set(access, { user });
      return json(res, 200, { access_token: access, token_type: "Bearer", expires_in: 600, id_token: sign(claims) });
    });
    return;
  }
  if (url.pathname === "/userinfo") {
    const grant = codes.get((req.headers.authorization ?? "").replace(/^Bearer /, ""));
    if (grant === undefined) return json(res, 401, { error: "invalid_token" });
    const { user } = grant;
    return json(res, 200, { sub: user.sub, email: user.email, name: user.name, groups: user.groups });
  }
  json(res, 404, { error: "not_found" });
}).listen(port, "127.0.0.1");
