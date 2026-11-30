#!/usr/bin/env node
// 決めた利用者として本体に GET を送り、答えるまでの時間を測る。検索の速さのような、応答時間の決まりを確かめる。
//   node timed.mjs <本体の URL> <利用者> <path> [回数]
// 利用者の名乗り方は session.mjs。一度目は温まっていないので捨て、残りの回数 (既定 5) の中央値と最大を出す。
// 標準出力の一行目は `TIMED status=<最後の status> median_ms=<中央値> max_ms=<最大> n=<回数>`、二行目は最後の答えの本文の頭。
import { session } from "./session.mjs";

const [base, user, path, countArg] = process.argv.slice(2);
if (base === undefined || user === undefined || path === undefined) {
  process.stderr.write("usage: timed.mjs <base url> <admin username or twin sub> <path> [count]\n");
  process.exit(2);
}
const count = Math.max(1, Math.min(50, Number(countArg ?? 5) || 5));
const { go, signIn } = session(base);
await signIn(user);
const url = new URL(path, base).toString();
await (await go(url)).text();
const times = [];
let last;
for (let i = 0; i < count; i++) {
  const started = performance.now();
  const response = await go(url);
  const body = await response.text();
  times.push(performance.now() - started);
  last = { status: response.status, body };
}
times.sort((a, b) => a - b);
const median = times[Math.floor(times.length / 2)];
process.stdout.write(`TIMED status=${last.status} median_ms=${median.toFixed(1)} max_ms=${times.at(-1).toFixed(1)} n=${count}\n${last.body.slice(0, 600)}\n`);
