#!/usr/bin/env node
// 起動した本体の SQLite に SQL を一つ流す。データを決まった形にしてから本体の振る舞いを見るときに使う。たとえば、検索の索引が
// できる前に上げた資料を作るには、資料を上げてから索引の行を消し、keep-data を付けて起動し直す。
//   node sql.mjs "<SQL>"
// DB は $DATA_DIR/slidev-spot.db。表の名前と形は、本体の internal/store/sqlite の migration を読んで決める。SELECT の行は JSON で、
// それ以外は変わった行の数を標準出力に書く。本体が DB を開いたままでも書けるよう、busy_timeout を長めに取る。
import { DatabaseSync } from "node:sqlite";
import { join } from "node:path";

const [statement] = process.argv.slice(2);
if (statement === undefined || statement.trim() === "") {
  process.stderr.write('usage: sql.mjs "<SQL>"\n');
  process.exit(2);
}
// DATA_DIR が無いときに作業ツリーへ空の DB を作らない。#47 で、playbook の置き場に slidev-spot.db ができていた。
if (process.env.DATA_DIR === undefined) {
  console.error("sql probe: DATA_DIR is not set; the rig's launch sets it");
  process.exit(2);
}
const file = join(process.env.DATA_DIR, "slidev-spot.db");
const db = new DatabaseSync(file);
db.exec("PRAGMA busy_timeout = 10000");
const query = db.prepare(statement);
if (/^\s*(select|with|pragma)\b/i.test(statement)) process.stdout.write(`${JSON.stringify(query.all(), null, 1)}\n`);
else process.stdout.write(`changes=${query.run().changes}\n`);
db.close();
