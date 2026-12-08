# Evidence: deleting a deck with the CLI the product serves

This report records a walk in the formica sandbox of `slidev-spot delete` (#79), run with the CLI the product serves
(`npx <PUBLIC_URL>/cli/slidev-spot.tgz`), and the tests run at the same time. Every line in a console block was copied from a run. The playbook steps at the end are a proposal, not output. Tokens are cut to
`ssp_…`, and share link tokens to `/s/…` and `/api/shared/…`. Nothing else was changed.

## Where it was run

- Commit: `29dc1c8` ("Document `delete` in both READMEs, cli/README.md and docs/reference.md"). The server already has
  `DELETE /api/decks/{id}` from #78 (`internal/appserver/api.go:97`), so this item adds no server code. The only changes not yet committed
  during the walk were the new `test/e2e/suite/delete.test.ts` and one row in `docs/reference.md`, and neither goes into the binary.
- Sandbox: Linux, Node v24.22.3, npm 11.19.1, Go 1.26.10, no docker.
- The variables are the rig's (`.formica/rigs/riita10069__slidev-spot.json`): `BASE=PUBLIC_URL=http://127.0.0.1:3000`,
  `DECKS_URL=http://127.0.0.1:3001`, `DATA_DIR=/tmp/slidev-spot-data`, `DECKS=/tmp/slidev-spot-decks`, `ADMIN_USERNAME=admin`, and SSO
  against the rig's test identity provider at `OIDC_ISSUER=http://127.0.0.1:4180` (`$FORMICA_PLAYBOOK/twins/oidc.mjs`, already running).
  `$FORMICA_PLAYBOOK` is the copy of `.formica/playbooks/riita10069__slidev-spot` that the rig puts in the sandbox.

## Building and starting the product

`make build` exited 0, ending with `CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/slidev-spot ./cmd/slidev-spot`. The
product was then started with the rig's own launch command, which stops any running product, empties `DATA_DIR`, unpacks the
playbook's decks into `$DECKS` and runs `make run`. After the build output, its log starts with these lines:

```console
exec ./bin/slidev-spot
time=2026-12-07T23:59:30.182Z level=INFO msg="created the first admin" username=admin
time=2026-12-07T23:59:30.182Z level=INFO msg=ready port=3000 decks_port=3001 public_url=http://127.0.0.1:3000 decks_url=http://127.0.0.1:3001 data_dir=/tmp/slidev-spot-data database=sqlite files=volume oidc_issuer=http://127.0.0.1:4180 startup_ms=356
```

## The walk

The walk was one script. It prints each command as `$ …` before its output, and `exit N` where it echoes `$?`. Aiko and Ben are users
of the test identity provider (`u-aiko`, `u-ben`). A `tools/list` call through the playbook's `mcp/call.mjs` signs each of them in once,
which creates the SSO user. Their personal API tokens come from `bin/slidev-spot token create --sso`. Aiko's MCP access token comes
from the playbook's `e2e/token.mjs` (OAuth through the test identity provider). The admin's session cookie comes from
`POST /api/session`. The `kpis` lines add up `weeks[].counts.delete` from `GET /api/admin/kpis`, over all weeks and for the current
week. `RANDOM_ID` is 8 random bytes in hex, an id that no deck has.

```console
$ MCP_USER=u-aiko node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE tools/list   # signs aiko in through the SSO twin (creates the user)
search_decks
read_deck
set_visibility
exit 0
(same for u-ben) exit 0
$ bin/slidev-spot token create --user aiko@example.com --name walk-aiko --sso  ->  ssp_…
$ bin/slidev-spot token create --user ben@example.com --name walk-ben --sso  ->  ssp_…
(aiko's MCP OAuth access token from e2e/token.mjs: 47 characters, not shown)

## 1. publish with the served CLI
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz publish $DECKS/sales-pitch --prebuilt $DECKS/sales-pitch/dist --name walk-delete-me --json
{"id":"47464005a4e7b831","name":"walk-delete-me","title":"Lumen Analytics — 導入のご提案","url":"http://127.0.0.1:3000/decks/47464005a4e7b831","created":true,"version":1}
exit 0
ID=47464005a4e7b831 RANDOM_ID=80221644b0ef1ec7

## 2. kpis before
$ curl -H 'cookie: <admin session>' $BASE/api/admin/kpis   # delete counts summed
delete (all weeks): {"screen":0,"cli":0,"mcp":0}   current week: {"cli":0,"mcp":0,"screen":0}

## 3. share link, MCP before the delete
$ curl -H 'authorization: Bearer ssp_…' -d '{"expiresIn":3600}' $BASE/api/decks/47464005a4e7b831/links
{"id":1,"version":1,"createdAt":"2026-12-08T00:00:17Z","expiresAt":"2026-12-08T01:00:17Z","url":"http://127.0.0.1:3000/s/…"}
$ curl $BASE/api/shared/…
HTTP 200
$ MCP_TOKEN=… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"Lumen"}' | grep -c 47464005a4e7b831
1
$ MCP_TOKEN=… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE read_deck '{"deck_id":"47464005a4e7b831"}' | head -3
{"id":"47464005a4e7b831","title":"Lumen Analytics — 導入のご提案","url":"http://127.0.0.1:3000/decks/47464005a4e7b831","page_count":4,"pages":[{"page":1,"url":"http://127.0.0.1:3000/decks/47464005a4e7b831/1","markdown":"# Lumen Analytics\n\n導入のご提案 · Proposal\n\n<img src=\"/logo.svg\" class=\"w-24 mt-8\" alt=\"Lumen logo\">\n\n<!--\n最初に会社の紹介を三十秒で。Keep this under thirty seconds.\n-->"},{"page":2,"url":"http://127.0.0.1:3000/decks/47464005a4e7b831/2","markdown":"## 課題 · Problem\n\n- レポートが週に一度しか出ない\n- 数字の定義が部署ごとに違う\n- Reports arrive once a week\n\n::right::\n\n## 解決 · Solution\n\n- 毎朝 9 時に自動で配信\n- 指標の定義を一か所で管理\n- Metrics defined once"},{"page":3,"url":"http://127.0.0.1:3000/decks/47464005a4e7b831/3","markdown":"# 導入効果\n\n<div class=\"grid grid-cols-3 gap-8 mt-8\">\n  <div><div class=\"text-5xl font-bold\">-80%</div><div class=\"opacity-60\">集計の時間</div></div>\n  <div><div class=\"text-5xl font-bold\">3×</div><div class=\"opacity-60\">意思決定の速さ</div></div>\n  <div><div class=\"text-5xl font-bold\">0</div><div class=\"opacity-60\">定義の食い違い</div></div>\n</div>\n\n<!--\n数字は導入した三社の平均。Averages across three customers.\n-->"},{"page":4,"url":"http://127.0.0.1:3000/decks/47464005a4e7b831/4","markdown":"# ありがとうございました\n\nThank you"}]}

## 4. delete --yes --json
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 47464005a4e7b831 --yes --json
{"id":"47464005a4e7b831","deleted":true}
exit 0

## 5. afterwards: API, share link, MCP answer as for a never-existing deck
$ curl -H 'authorization: Bearer ssp_…' $BASE/api/decks/47464005a4e7b831
{"error":{"code":"not_found","message":"Not found."}}
  HTTP 404
$ curl -H 'authorization: Bearer ssp_…' $BASE/api/decks/80221644b0ef1ec7
{"error":{"code":"not_found","message":"Not found."}}
  HTTP 404
$ curl -H 'authorization: Bearer ssp_…' $BASE/api/decks | grep -c 47464005a4e7b831
0
$ curl -i $BASE/api/shared/…   # headers minus Date
HTTP/1.1 404 Not Found
Cache-Control: no-store
Content-Type: application/json
X-Content-Type-Options: nosniff
Content-Length: 54

{"error":{"code":"not_found","message":"Not found."}}

$ curl -i $BASE/api/shared/…   # headers minus Date
HTTP/1.1 404 Not Found
Cache-Control: no-store
Content-Type: application/json
X-Content-Type-Options: nosniff
Content-Length: 54

{"error":{"code":"not_found","message":"Not found."}}

$ curl $BASE/s/…   # the share page itself (served without looking at the token)
HTTP 200
$ curl $BASE/s/…   # the share page itself (served without looking at the token)
HTTP 200
the two /s/ pages are byte-identical
$ MCP_TOKEN=… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"Lumen"}' | grep -c 47464005a4e7b831
0
$ MCP_TOKEN=… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE read_deck '{"deck_id":"47464005a4e7b831"}'
No deck with this deck_id was found. Check the id, or use search_decks to find the deck_id of a deck you can see.
exit 1
$ MCP_TOKEN=… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE read_deck '{"deck_id":"80221644b0ef1ec7"}'
No deck with this deck_id was found. Check the id, or use search_decks to find the deck_id of a deck you can see.
exit 1
$ ls $DATA_DIR/decks/47464005a4e7b831
ls: cannot access '/tmp/slidev-spot-data/decks/47464005a4e7b831': No such file or directory

## 6. a second user on aiko's deck vs a random id
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz publish $DECKS/sales-pitch --prebuilt $DECKS/sales-pitch/dist --name walk-keep-me --json
{"id":"29a2dbeb5ac67956","name":"walk-keep-me","title":"Lumen Analytics — 導入のご提案","url":"http://127.0.0.1:3000/decks/29a2dbeb5ac67956","created":true,"version":1}
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 29a2dbeb5ac67956 --yes --json
{"error":{"code":"not_found","message":"http://127.0.0.1:3000 has no deck 29a2dbeb5ac67956 of yours: check the id or the address (only a deck's owner can delete it)"}}
exit 1
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 80221644b0ef1ec7 --yes --json
{"error":{"code":"not_found","message":"http://127.0.0.1:3000 has no deck 80221644b0ef1ec7 of yours: check the id or the address (only a deck's owner can delete it)"}}
exit 1
identical once the id in the message is swapped
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 29a2dbeb5ac67956 --yes   # text mode
slidev-spot: http://127.0.0.1:3000 has no deck 29a2dbeb5ac67956 of yours: check the id or the address (only a deck's owner can delete it)
exit 1
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 80221644b0ef1ec7 --yes   # text mode
slidev-spot: http://127.0.0.1:3000 has no deck 80221644b0ef1ec7 of yours: check the id or the address (only a deck's owner can delete it)
exit 1
$ curl -H 'authorization: Bearer ssp_…' $BASE/api/decks/29a2dbeb5ac67956   # still there for its owner
HTTP 200

## 7. no terminal, no --yes: refused before any request
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 29a2dbeb5ac67956 < /dev/null
slidev-spot: delete asks before deleting, and it cannot ask here (no terminal, or --json): pass --yes to delete without asking
exit 2
$ SLIDEV_SPOT_URL=$BASE SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 29a2dbeb5ac67956 --json < /dev/null
{"error":{"code":"usage","message":"delete asks before deleting, and it cannot ask here (no terminal, or --json): pass --yes to delete without asking"}}
exit 2
$ SLIDEV_SPOT_URL=http://127.0.0.1:9 SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 29a2dbeb5ac67956 < /dev/null   # nothing listens on :9
slidev-spot: delete asks before deleting, and it cannot ask here (no terminal, or --json): pass --yes to delete without asking
exit 2
$ curl -H 'authorization: Bearer ssp_…' $BASE/api/decks/29a2dbeb5ac67956
HTTP 200
$ grep -c 'method=DELETE path=/api/decks/29a2dbeb5ac67956' product.log
2
$ grep 'method=DELETE path=/api/decks/' product.log   # every DELETE the product saw
level=INFO msg=request method=DELETE path=/api/decks/47464005a4e7b831 status=204 ms=3
level=INFO msg=request method=DELETE path=/api/decks/29a2dbeb5ac67956 status=404 ms=0
level=INFO msg=request method=DELETE path=/api/decks/80221644b0ef1ec7 status=404 ms=0
level=INFO msg=request method=DELETE path=/api/decks/29a2dbeb5ac67956 status=404 ms=0
level=INFO msg=request method=DELETE path=/api/decks/80221644b0ef1ec7 status=404 ms=0

## 8. kpis after
delete (all weeks): {"screen":0,"cli":1,"mcp":0}   current week: {"cli":1,"mcp":0,"screen":0}
```

What the walk shows:

- **Publish and delete.** The served CLI published the deck (`exit 0`). `delete <id> --yes --json` then printed exactly
  `{"id":"47464005a4e7b831","deleted":true}` and exited 0. The product log shows one `DELETE /api/decks/47464005a4e7b831 status=204`.
- **Afterwards the deck answers as one that never existed**:
  - `GET /api/decks/<id>` gave the same `404` and body as the random id, and `GET /api/decks` no longer lists the deck.
  - The share link's `GET /api/shared/<token>` gave `200` before the delete. After it, the status, headers (all but `Date`) and body
    were the same as for a random token.
  - The `/s/<token>` page is `200` for both tokens and byte-identical, because the product serves that page without looking at the
    token (see `internal/appserver/appserver.go`). The page's API call is what tells a person that the link does not work.
  - MCP `search_decks` with `Lumen` found the deck once before the delete and zero times after it. `read_deck` gave the same error
    text and exit 1 for the deleted id as for the random id.
  - The deck's directory under `$DATA_DIR/decks/` is gone.
- **Another user's deck.** Ben's `delete --yes --json` on Aiko's deck, and on the random id, both exited 1 with `not_found`. Their
  outputs are byte-identical once the id in the message is swapped (`cmp`), and so are the text-mode lines. Aiko's deck still answers
  `200` for her.
- **No terminal and no `--yes`.** With stdin from `/dev/null`, `delete <id>` and `delete <id> --json` both exited 2 (`usage` in JSON)
  and deleted nothing: the deck still answers `200`. Nothing went over the network either:
  - With `SLIDEV_SPOT_URL=http://127.0.0.1:9` (nothing listens there), the run gave the same refusal and exit 2, not a connection
    error.
  - The product log has two DELETE requests for that deck. Both are Ben's refused `404`s from step 6, and none comes from step 7.
- **KPIs.** `delete` went from `{"screen":0,"cli":0,"mcp":0}` to `{"screen":0,"cli":1,"mcp":0}`: up by exactly 1 for the CLI, with all
  weeks added up and for the current week alone. The four refused DELETEs were not counted.

## Tests

| Command | Result |
|---|---|
| `npm --prefix test/e2e run typecheck` | exit 0 |
| `E2E_TARGET=binary make e2e` with only `suite/delete.test.ts` in `suite/` (the others moved aside and then put back) | exit 0, 3 passed, 0 failed, 9.4 s |
| `make test` | exit 0. Go: every package `ok`. UI (vitest): 361 passed. CLI: 107 passed. e2e tool and unit tests: 99 passed |
| `E2E_TARGET=binary make e2e` (the full suite) | exit 0, 86 passed, 0 failed, 0 skipped, 90.6 s. Startup 0.43 s, deck open 0.25 s, 22 MB (contents) |
| The rig's verify tool (checks unit, storybook, backends; playbook health, measure, home-loads) | "Checks passed: unit, storybook, backends. Playbook passed: health, measure, home-loads." |
| `sh $FORMICA_PLAYBOOK/e2e/measure.sh $BASE` | `MEASURE image=22.0MB_contents healthz_ms=4 deck_open_ms=unknown`, exit 0 |

`make e2e` with the default `E2E_TARGET=image` was not run, because the sandbox has no docker. `bin/slidev-spot` is 22,020,258 bytes.
No product code changed in this item, so it adds nothing to the size.

The new `test/e2e/suite/delete.test.ts` runs the same CLI in three tests:

1. **The owner deletes a deck.** A member publishes the sales-pitch build with `publish --prebuilt --json`, then runs
   `delete <id> --yes --json`. The test checks that:
   - stdout is `{"id","deleted":true}` alone, and stderr is empty;
   - `GET /api/decks/<id>` is the same `404 not_found` as a random id;
   - the deck is not in `GET /api/decks`;
   - the admin's `delete` counts went up by one for `cli` only;
   - a second delete of the same id is `not_found`.
2. **Another member's delete.** It gets the same stdout and stderr as for a random id (with the id swapped), and the deck still
   answers `200` for its owner.
3. **No `--yes` and no terminal.** `delete <id>` with the harness's pipes instead of a terminal exits 2: `usage` with `--json`, one
   `slidev-spot: …--yes…` line on stderr without it. The deck still answers `200`.

## Proposed playbook steps

These steps are proposed for a person to add to `.formica/playbooks/riita10069__slidev-spot/manual/ai-agent.md`. The builder does not
edit `.formica/`. They use the probes and helpers the manual already uses (`mcp-as`, `publish`, `bin/slidev-spot token create --sso`).

```markdown
### 置いた資料を agent が消す

1. Chika として一度 `mcp-as u-chika tools/list` を呼び、作業ツリーの `bin/slidev-spot token create --user chika@example.com --name walk-delete --sso` で個人の API token を作る。token は `ssp_` までだけを記録する。
2. その token で、`npx <本体の URL>/cli/slidev-spot.tgz publish "$DECKS/sales-pitch" --prebuilt "$DECKS/sales-pitch/dist" --name walk-delete --json` を流し、出た `id` を記録する。資料の API で共有リンクを一つ作り (`POST /api/decks/<id>/links`)、`GET /api/shared/<token>` が 200 を返すことを見る。`mcp-as u-chika search_decks '{"query":"Lumen"}'` にその id が出ることを見る。
3. 管理者で `GET /api/admin/kpis` の `delete` の数を記録する。
4. `delete <id> --yes --json` を流す。標準出力が `{"id":"<id>","deleted":true}` の一行だけで、終了コードが 0 であることを見る。違えば落ちとする。
5. 消したあと、次のどれも、一度も無かった資料と同じ答えであることを見る。比べる相手は、ランダムな 16 桁の hex の id と、ランダムな共有リンクの token。一つでも違えば落ちとする。
   - `GET /api/decks/<id>` が `404` の `not_found` を返す。`GET /api/decks` にその資料が出ない。
   - `GET /api/shared/<token>` の status と body と、Date を除いた header。
   - `mcp-as u-chika search_decks '{"query":"Lumen"}'` にその id が出ない。`mcp-as u-chika read_deck '{"deck_id":"<id>"}'` の誤りの文。
6. 管理者の `GET /api/admin/kpis` の `delete` の `cli` が、ちょうど 1 増えたことを見る。`screen` と `mcp` は変わらない。違えば落ちとする。

### 確かめずには消さない、持ち主でなければ消せない

7. Chika がもう一つ資料を置く (手順 2 と同じに、`--name walk-keep`)。
8. 端末の無いところで、`--yes` を付けずに `delete <id> < /dev/null` と `delete <id> --json < /dev/null` を流す。どちらも終了コード 2 で、`--json` では誤りの code が `usage` であることを見る。`SLIDEV_SPOT_URL` を誰も待ち受けていない URL (`http://127.0.0.1:9`) にしても、同じ誤りで終わることを見る (要求を一つも送っていない)。資料がまだ開けることを見る。どれかが違えば落ちとする。
9. Ben として `mcp-as u-ben tools/list` を呼び、Ben の個人の API token を作る。その token で、Chika の資料の id とランダムな 16 桁の hex の id に、`delete <id> --yes --json` を流す。どちらも終了コード 1 で code が `not_found` であり、文の中の id を入れ替えると出力が一字も違わないことを見る。違えば落ちとする (持ち主でない資料があることが漏れる)。そのあと、Chika の資料が Chika にまだ開けることを見る。
```
