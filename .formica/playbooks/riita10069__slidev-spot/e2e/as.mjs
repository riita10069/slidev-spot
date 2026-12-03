#!/usr/bin/env node
// 決めた利用者として名乗り、本体の API に一つ要求を送って、status と本文を出す。名乗らない api の probe では、自分の資料の版の一覧、
// 版を戻す操作、見せる範囲の変更、ほかの人から見えるかのような、名乗った人ごとの振る舞いを確かめられなかった (#8)。
//   node as.mjs <本体の URL> <利用者> <method> <path> [JSON の本文]
// 利用者の名乗り方は session.mjs。標準出力の一行目は `AS status=<status> user=<利用者>`、二行目からは本文 (長ければ頭の 4000 文字)。
// 2xx でなければ exit 1 にする。断られることを確かめる step は、step definition の expect に failed を書く。
import { session } from "./session.mjs";

const [base, user, methodArg, path, body] = process.argv.slice(2);
if (base === undefined || user === undefined || methodArg === undefined || path === undefined) {
  process.stderr.write("usage: as.mjs <base url> <admin username or twin sub> <method> <path> [json body]\n");
  process.exit(2);
}
const method = methodArg.toUpperCase();
if (!/^(GET|POST|PUT|PATCH|DELETE)$/.test(method)) {
  process.stderr.write(`unknown method ${methodArg}\n`);
  process.exit(2);
}
const { origin, go, signIn } = session(base);
await signIn(user);
const response = await go(new URL(path, base).toString(), {
  method,
  headers: { origin, ...(body === undefined ? {} : { "content-type": "application/json" }) },
  ...(body === undefined ? {} : { body }),
});
const text = await response.text();
process.stdout.write(`AS status=${response.status} user=${user}\n${text.slice(0, 4000)}\n`);
process.exit(response.status >= 200 && response.status < 300 ? 0 : 1);
