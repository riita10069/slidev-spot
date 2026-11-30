// playbook の probe が、決めた利用者として本体に名乗るための共通の処理。publish.mjs と timed.mjs が使う。
// 利用者が rig の ADMIN_USERNAME なら password で、それ以外は twin の IdP の sub (u-aiko、u-ben、u-chika) として SSO で名乗る。
// origin ごとに cookie を持ち、本体と twin の IdP の cookie を取り違えない。
export function session(base) {
  const origin = new URL(base).origin;
  const jars = new Map();
  const jar = (url) => {
    const key = new URL(url).origin;
    if (!jars.has(key)) jars.set(key, new Map());
    return jars.get(key);
  };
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
  async function signIn(user) {
    const admin = process.env.ADMIN_USERNAME ?? "admin";
    if (user === admin) {
      const signed = await go(new URL("/api/session", base).toString(), {
        method: "POST",
        headers: { "content-type": "application/json", origin },
        body: JSON.stringify({ username: admin, password: process.env.ADMIN_PASSWORD ?? "" }),
      });
      if (!signed.ok) throw new Error(`password sign-in as ${admin} answered ${signed.status}: ${(await signed.text()).slice(0, 200)}`);
      return;
    }
    // 本体の SSO を始め、twin の IdP の authorize に名乗る人を渡し、本体の callback まで歩く。
    let url = new URL("/auth/oidc/start", base).toString();
    for (let hop = 0; hop < 15; hop++) {
      const next = new URL(url);
      if (next.origin !== origin && next.pathname === "/authorize") next.searchParams.set("login_hint", user);
      const response = await go(next.toString());
      const location = response.headers.get("location");
      if (location === null) {
        if (next.origin === origin && response.ok) return;
        throw new Error(`SSO as ${user} stuck at ${next.pathname} (${response.status}): ${(await response.text()).slice(0, 200)}`);
      }
      const target = new URL(location, next);
      if (target.origin === origin && !target.pathname.startsWith("/auth/")) return;
      url = target.toString();
    }
    throw new Error(`SSO as ${user} did not come back to ${origin}`);
  }
  return { origin, go, signIn };
}
