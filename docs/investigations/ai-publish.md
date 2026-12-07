# Investigation: can an AI client publish a deck by itself?

This report asks whether an AI agent can publish a deck to slidev-spot without a person's help, in two cases: an agent that can run shell
commands (FR-001), and a client that only speaks MCP (FR-002). It starts with what was run in a sandbox. The rest of the report builds on it.

## Walked in the sandbox

Walked on 2026-12-07 at commit `8f1d2f7` (Implement #72), in the formica sandbox (Linux, Node v24.22.3, npm 11.19.1, Go 1.26.10).
`$FORMICA_PLAYBOOK` is `.formica/playbooks/riita10069__slidev-spot`, and the other variables come from the rig
(`.formica/rigs/riita10069__slidev-spot.json`): `BASE=http://127.0.0.1:3000`, `PUBLIC_URL=http://127.0.0.1:3000`,
`DATA_DIR=/tmp/slidev-spot-data`, `DECKS=/tmp/slidev-spot-decks`, `ADMIN_USERNAME=admin`, and SSO on, with the rig's test identity provider
at `OIDC_ISSUER=http://127.0.0.1:4180`. Tokens in the output are cut to their prefix (`ssp_…`, `ssa_…`); nothing else is changed, except where a line says `…`.

### Launching the product

As the rig launches it: the test identity provider, a fresh data directory, the test decks unpacked, then `make run`.

```console
$ node "$FORMICA_PLAYBOOK/twins/oidc.mjs" &
$ rm -rf "$DATA_DIR" "$DECKS" && mkdir -p "$DATA_DIR" && sh "$FORMICA_PLAYBOOK/data/unpack-decks.sh" "$DECKS"
design-review
sales-pitch
team-theme
$ make run
…
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/slidev-spot ./cmd/slidev-spot
exec ./bin/slidev-spot
time=2026-12-07T08:17:07.420Z level=INFO msg="created the first admin" username=admin
time=2026-12-07T08:17:07.421Z level=INFO msg=ready port=3000 decks_port=3001 public_url=http://127.0.0.1:3000 decks_url=http://127.0.0.1:3001 data_dir=/tmp/slidev-spot-data database=sqlite files=volume oidc_issuer=http://127.0.0.1:4180 startup_ms=351
$ curl -s -o /dev/null -w 'healthz %{http_code}\n' "$BASE/healthz"
healthz 200
```

Finished: the product was up.

### Walk 1: an agent with a shell (FR-001)

This walk follows README.md, `## For AI clients` → `### Publishing with the CLI`, as written. The README makes a personal token with
`docker exec slidev-spot /slidev-spot token create --user <name> --name <label>`. The sandbox has no docker, so it ran the same binary
directly, with the rig's `DATA_DIR`:

```console
$ bin/slidev-spot token create --user admin --name walk1-agent
ssp_…
$ echo "exit $?"
exit 0
```

The form without `--local` worked, even with SSO on, so `--local` was not needed. The rig's `cli-personal` probe passes `--local`. The binary's
usage line is `usage: slidev-spot token create --user <username> --name <name> [--local|--sso]`.

Then, in the team-theme test deck. It has `slides.md`, a `theme/` folder and a ready `dist/`, and no `package.json`:

```console
$ cd "$DECKS/team-theme"
$ ls
dist  slides.md  theme
$ export SLIDEV_SPOT_URL=http://localhost:3000
$ export SLIDEV_SPOT_TOKEN=ssp_…
$ time (timeout 500 npx http://localhost:3000/cli/slidev-spot.tgz publish . ; echo "exit $?") 2>&1 | tail -40
…
dist/assets/index-CdBK9Rs3.css                   85.69 kB │ gzip: 16.17 kB
…
dist/assets/modules/vue-LvSGdfaV.js              84.33 kB │ gzip: 31.42 kB
dist/assets/index-BBoHallW.js                   114.67 kB │ gzip: 42.05 kB
dist/assets/modules/shiki-DIWv2sXn.js           228.74 kB │ gzip: 81.18 kB

✓ built in 1.74s
slidev-spot: published "四半期の振り返り" as the new deck team-theme (version 1)
http://127.0.0.1:3000/decks/13f7b77b4348ea7a
exit 0

real	1m38.024s
user	0m17.885s
sys	0m2.283s
```

The publish command is the README's `npx http://localhost:3000/cli/slidev-spot.tgz publish .` with no `--prebuilt`. It was wrapped in `time`,
`timeout` and `tail -40` to time it and keep the output short, so the first part of the output (npx fetching the CLI and Slidev starting)
was not kept. npm was reachable from the sandbox, and there is no `package.json`, so the CLI built the deck with `@slidev/cli` from npm, as
the README says. The build itself took 1.74 s, and the whole command took 1 min 38 s, most of it fetching packages. Finished: the deck
was published and its URL was printed alone on the last line. The build wrote `dist/` and `node_modules/` into the deck's folder. The deck
built, so the optional `--prebuilt dist` step was not needed and was not run.

The README's `search` line, run as written:

```console
$ npx http://localhost:3000/cli/slidev-spot.tgz search 導入 --tag sales
slidev-spot: no decks match
$ echo "exit $?"
exit 0
```

It finished, but found nothing. That is correct: the README's example words fit the sales-pitch deck, and admin had published only
team-theme. An extra search, not in the README, for a word from the deck that was just published:

```console
$ npx http://localhost:3000/cli/slidev-spot.tgz search 振り返り
四半期の振り返り [quarterly, 振り返り, team]
  http://127.0.0.1:3000/decks/13f7b77b4348ea7a
  四半期の振り返り 2026 Q3 · Quarterly review よかったこと 障害の数が半分になった 新しい人が二週間で一人立ちした 次にやること 夜間の当番を減らす 設計レビューを週一にする
$ echo "exit $?"
exit 0
```

Then the walk checked through MCP, as the deck's owner admin, that the deck can be found and its pages read. The first try used the
mcp-as probe form:

```console
$ MCP_USER=admin node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"振り返り"}'
file:///workspace/.formica/playbooks/riita10069__slidev-spot/e2e/token.mjs:53
    if (form === null) throw new Error(`stuck at ${next} (${response.status})`);
                             ^

Error: stuck at http://127.0.0.1:4180/authorize?client_id=slidev-spot&…&login_hint=admin (400)
…
Error: Command failed: /usr/local/bin/node /workspace/.formica/playbooks/riita10069__slidev-spot/e2e/token.mjs http://127.0.0.1:3000 admin
…
$ echo "exit ${PIPESTATUS[0]}"
exit 1
```

It stopped at the OAuth sign-in. `e2e/token.mjs` signs in only through the test identity provider, with `login_hint`. The test identity
provider has no user `admin` (it answers `400`), and `admin` is the local password account. A personal `ssp_` token is not accepted on
`/mcp` either:

```console
$ MCP_TOKEN=ssp_… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"振り返り"}'
initialize: HTTP 401 {"error":"invalid_token","error_description":"The access token is malformed, expired or revoked, or not for this server. Authorize again."}
$ echo "exit $?"
exit 1
```

The workaround was a copy of `token.mjs` at `/tmp/admintoken.mjs` that adds three lines before the OAuth flow. They sign admin in with the
password (`POST /api/session` with an `Origin` header), so that the authorize step finds the session and shows the consent page. The OAuth
flow itself (register, PKCE, consent, token) is unchanged:

```console
$ diff $FORMICA_PLAYBOOK/e2e/token.mjs /tmp/admintoken.mjs
33a34,36
> // Added for the walk: sign the local admin in with the password first, so authorize finds a session and shows the consent page.
> const signin = await go(new URL("/api/session", base).toString(), { method: "POST", headers: { "content-type": "application/json", origin: new URL(base).origin }, body: JSON.stringify({ username: user, password: process.env.ADMIN_PASSWORD }) });
> if (!signin.ok) throw new Error(`password sign-in failed: ${signin.status}`);
$ T=$(node /tmp/admintoken.mjs $BASE admin) && echo "token ${T:0:6}…"
token ssa_…
$ MCP_TOKEN=$T node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"振り返り"}'
{"decks":[{"id":"13f7b77b4348ea7a","title":"四半期の振り返り","tags":["quarterly","振り返り","team"],"url":"http://127.0.0.1:3000/decks/13f7b77b4348ea7a","snippet":"四半期の振り返り 2026 Q3 · Quarterly review よかったこと 障害の数が半分になった 新しい人が二週間で一人立ちした 次にやること 夜間の当番を減らす 設計レビューを週一にする"}],"more":false}
$ echo "exit $?"
exit 0
$ MCP_TOKEN=$T node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE read_deck '{"deck_id":"13f7b77b4348ea7a","from_page":1,"to_page":2}'
{"id":"13f7b77b4348ea7a","title":"四半期の振り返り","url":"http://127.0.0.1:3000/decks/13f7b77b4348ea7a","page_count":3,"pages":[{"page":1,"url":"http://127.0.0.1:3000/decks/13f7b77b4348ea7a/1","markdown":"# 四半期の振り返り\n\n2026 Q3 · Quarterly review"},{"page":2,"url":"http://127.0.0.1:3000/decks/13f7b77b4348ea7a/2","markdown":"## よかったこと\n\n- 障害の数が半分になった\n- 新しい人が二週間で一人立ちした"}]}
$ echo "exit $?"
exit 0
```

Finished, with one caveat. With a shell and the personal `ssp_` token, the agent made the token, built and published the deck, and
searched it with the CLI, all without help. The MCP step did not work with what the agent had. The `ssp_` token gets `401` on `/mcp`, and
docs/reference.md:307-309 documents that on purpose: `/mcp` takes OAuth access tokens only. The playbook's `mcp/call.mjs` with
`MCP_USER=admin` cannot get an OAuth token for the local admin either. The deck was found and read through MCP only after the patched
helper signed admin in with `ADMIN_PASSWORD`. That stands in for a person signing in and allowing the client in a browser, so this
step does not show the agent working alone.

### Walk 2: a client with MCP only (FR-002)

This walk used only `$FORMICA_PLAYBOOK/mcp/call.mjs` as the test identity provider's user `u-aiko`, in the mcp-as probe form. Its
`token.mjs` gets the OAuth access token through the same sign-in and consent an MCP client goes through.

**Setup done by the rig, not by the client.** First the rig's publish probe published a deck for u-aiko. This is not something the MCP
client did:

```console
$ DECKS=$DECKS node $FORMICA_PLAYBOOK/e2e/publish.mjs $BASE u-aiko sales-pitch
201 {"id":"2e0904dc04bbec53","name":"sales-pitch","title":"Lumen Analytics — 導入のご提案","tags":["sales","proposal","営業"],"version":1,"url":"http://127.0.0.1:3000/decks/2e0904dc04bbec53","updatedAt":"2026-12-07T08:19:35Z","owner":true,"visibility":{"level":"private","groups":[]}}
$ echo "exit $?"
exit 0
```

What the client sees:

```console
$ export MCP_USER=u-aiko
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE tools/list
search_decks
read_deck
set_visibility
$ echo "exit $?"
exit 0
```

There are three tools: `search_decks`, `read_deck` and `set_visibility`. The client tried to publish without a shell, with a tool name
that looks like publishing:

```console
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE publish_deck '{"name":"sales-pitch"}'
tools/call: Unknown tool. The tools are search_decks, read_deck and set_visibility.
$ echo "exit $?"
exit 1
```

It stopped here. The server answers a JSON-RPC error, `-32602` (`codeInvalidParams`, `internal/mcp/server.go:47`), with the message from
`internal/mcp/server.go:323`. The tool list (`internal/mcp/tools.go:70-107`) has no publish tool. No tool takes files either: the only
arguments are `query` and `tag` (strings), `deck_id` (a string), `from_page` and `to_page` (integers), `level` (one of four strings) and
`groups` (an array of strings), and every schema sets `"additionalProperties":false`. So the MCP tools cannot publish a deck.

What still works through MCP alone:

```console
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"導入","tag":"sales"}'
{"decks":[{"id":"2e0904dc04bbec53","title":"Lumen Analytics — 導入のご提案","tags":["sales","proposal","営業"],"url":"http://127.0.0.1:3000/decks/2e0904dc04bbec53","snippet":"Lumen Analytics 導入のご提案 · Proposal 最初に会社の紹介を三十秒で。Keep this under thirty seconds. 課題 · Problem レポートが週に一度しか出ない 数字の定義が部署…"}],"more":false}
$ echo "exit $?"
exit 0
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE read_deck '{"deck_id":"2e0904dc04bbec53","from_page":2,"to_page":2}'
{"id":"2e0904dc04bbec53","title":"Lumen Analytics — 導入のご提案","url":"http://127.0.0.1:3000/decks/2e0904dc04bbec53","page_count":4,"pages":[{"page":2,"url":"http://127.0.0.1:3000/decks/2e0904dc04bbec53/2","markdown":"## 課題 · Problem\n\n- レポートが週に一度しか出ない\n- 数字の定義が部署ごとに違う\n- Reports arrive once a week\n\n::right::\n\n## 解決 · Solution\n\n- 毎朝 9 時に自動で配信\n- 指標の定義を一か所で管理\n- Metrics defined once"}]}
$ echo "exit $?"
exit 0
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE set_visibility '{"deck_id":"2e0904dc04bbec53","level":"groups","groups":["everyone"]}'
{"id":"2e0904dc04bbec53","level":"groups","groups":["everyone"]}
$ echo "exit $?"
exit 0
```

A quote the client can make from `read_deck`, page 2 of the deck, at <http://127.0.0.1:3000/decks/2e0904dc04bbec53/2>:

> ## 課題 · Problem
>
> - レポートが週に一度しか出ない
> - 数字の定義が部署ごとに違う
> - Reports arrive once a week

Finished. Through MCP alone the client could find the deck, read a page with its URL, and share it with the group `everyone`. It could not
publish a deck through the MCP tools. Not walked: the walk's token came from `e2e/token.mjs`, which asks for it without `resource`. By
docs/reference.md:283-285, such a token is also taken on `POST /api/decks`. Publishing that way needs a client that can send a multipart
upload outside MCP, so it is outside this walk. That it works is read from the docs only.

### Limits in the code

Read from the code at `8f1d2f7`, and from the docs in the last row (not walked):

| Where | Limit |
| --- | --- |
| `internal/mcp/server.go:40` (used at `:147` with `http.MaxBytesReader`) | A `/mcp` request body is capped at 64 KiB: `const maxBody = 64 << 10` (65,536 bytes). The comment at `:39` says the largest expected body is "a tools/call with a query". |
| `internal/appserver/decks.go:21` (used at `:177`) | A publish's whole multipart body is capped at 200,000,000 bytes: `var maxPublishBytes int64 = 200_000_000`. |
| `internal/decks/extract.go:23` (checked at `:64`) | The uploaded `dist` may create at most 50,000 files and directories: `maxDistEntries = 50_000`. The CLI tells the user both publish caps when it is refused (`cli/src/i18n.ts:63`): "keep dist under 200 MB and 50,000 files, and slides.md under 10 MiB". |
| `internal/decks/service.go:114` (checked at `:238-243`) | `slides.md` is capped at 10 MiB: `var maxSlidesBytes int64 = 10 << 20`. |
| `docs/reference.md:283-285` | An OAuth access token issued without `resource` or for `PUBLIC_URL/api` is accepted on `/api`, and "reaches only `GET` and `POST /api/decks`, everything under `/api/decks/{id}`, `GET /api/me` and `GET /api/me/groups`". So, by the docs, an OAuth access token can publish through `POST /api/decks`; this was not walked. `docs/reference.md:422` says the same for the CLI's `--token`. |

### Sizes of the test decks (FR-004, measured part)

The three test decks, unpacked fresh from the playbook into `/tmp/measure-decks`. Walk 1's build rewrote `$DECKS/team-theme/dist`, so the
copy in `$DECKS` was not used. The counted files are each deck's `dist/` plus its `slides.md`: what a publish sends. "base64" is the size of
that tarball in base64 without line breaks. It is what a JSON tool argument would have to carry.

```sh
sh "$FORMICA_PLAYBOOK/data/unpack-decks.sh" /tmp/measure-decks >/dev/null
cd /tmp/measure-decks && for d in sales-pitch design-review team-theme; do
  files=$(find $d/dist $d/slides.md -type f | wc -l)
  bytes=$(find $d/dist $d/slides.md -type f -printf '%s\n' | awk '{s+=$1} END {print s}')
  tgz=$(tar -C $d -cz dist slides.md | wc -c)
  b64=$(tar -C $d -cz dist slides.md | base64 -w0 | wc -c)
  md=$(wc -c < $d/slides.md)
  echo "$d files=$files bytes=$bytes slides_md=$md tgz=$tgz b64=$b64"
done
```

```text
sales-pitch files=44 bytes=802999 slides_md=1311 tgz=327747 b64=436996
design-review files=137 bytes=6384722 slides_md=1034 tgz=1939222 b64=2585632
team-theme files=42 bytes=784031 slides_md=486 tgz=322310 b64=429748
```

| Deck | Files (`dist/` + `slides.md`) | Uncompressed bytes | of which `slides.md` | `tar -cz` bytes | base64 of the tarball | base64 ÷ 64 KiB `/mcp` cap |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| sales-pitch | 44 | 802,999 | 1,311 | 327,747 | 436,996 | 6.7× |
| design-review | 137 | 6,384,722 | 1,034 | 1,939,222 | 2,585,632 | 39.5× |
| team-theme | 42 | 784,031 | 486 | 322,310 | 429,748 | 6.6× |

Each test deck's tarball in base64 is several times the 65,536-byte `/mcp` body cap, even the smallest one. Each is far below the
200,000,000-byte publish cap of `POST /api/decks`. Each `slides.md` alone is about 1 KB, far below its 10 MiB cap.

### Unit tests

```console
$ make test
…
ok  	github.com/riita10069/slidev-spot/internal/mcp	0.066s
…
 Test Files  32 passed (32)
      Tests  361 passed (361)
…
ℹ pass 89
ℹ fail 0
…
ℹ pass 99
ℹ fail 0
$ echo "exit $?"
exit 0
```

Finished: `make test` is green (every Go package `ok`, the UI's 361 tests, the CLI's 89 and the tools' 99 pass), in 2 min 52 s.

## From documentation

This part is kept apart from the walks above. It was read on 2026-12-07. Only two things in it were run in the sandbox, and
neither touched the product: the token count in "Does a deck fit in one tool call?", and `make test` in "Unit tests for this part".
Everything else comes from documentation, or from the code where a line says so. The MCP pages on modelcontextprotocol.io and the GitHub Copilot pages on
docs.github.com were fetched with `web_fetch`. The other clients' documentation sites are not on the formica sandbox's list of sites
`web_fetch` may read. For those, the row cites the page that a web search returned, and the cell says what that page's excerpt
says. Those pages were not read in full.

### Which clients can publish by themselves (FR-003, SC-002)

"Shell and Node" means the agent can run commands such as `npx` on the machine the user works on. "Remote MCP" means the client
connects to a server URL over Streamable HTTP and signs in with OAuth, as slidev-spot's `/mcp` requires. "Shell-capable" clients can
publish the way Walk 1 did. "MCP-only" clients can only use the three MCP tools, and Walk 2 showed that none of them publishes.
In the status column, `walked` marks the two stand-ins that the walks above actually ran. Every other row is `from documentation`:
nothing was run for it. A cell marked `guess` is not in the cited documentation.

| Client | Shell and Node | Remote MCP over Streamable HTTP with OAuth | Group | Source | Status |
| --- | --- | --- | --- | --- | --- |
| The formica sandbox agent (stand-in for a shell-capable agent) | yes | partial: OAuth to `/mcp` worked only through the patched helper `/tmp/admintoken.mjs`, which first signs admin in with `ADMIN_PASSWORD`, standing in for a person signing in. The personal `ssp_` token gets `401` on `/mcp`. | shell-capable | Walk 1 above | `walked` |
| The playbook's `mcp/call.mjs` (stand-in for an MCP-only client) | no shell used | yes: OAuth through `e2e/token.mjs`, then JSON-RPC over HTTP POST | MCP-only | Walk 2 above | `walked` |
| Claude Code | yes: the tools table describes `Bash` as "Executes shell commands in your environment" | yes: `claude mcp add --transport http <name> <url>`, and "HTTP supports OAuth" | shell-capable | <https://code.claude.com/docs/en/tools-reference>, <https://code.claude.com/docs/en/mcp> (search excerpts) | `from documentation` |
| OpenAI Codex CLI | partial: it runs commands, but "By default, the agent runs with network access turned off", so reaching the server needs a changed sandbox setting or the user's approval | yes: a server can be added as "STDIO or Streamable HTTP", and "For a server that supports OAuth, run `codex mcp login <server-name>`" | shell-capable | <https://developers.openai.com/codex/agent-approvals-security>, <https://developers.openai.com/codex/mcp> (search excerpts) | `from documentation` |
| Gemini CLI | yes: `run_shell_command` "allows the Gemini model to execute commands directly on your system's shell" | yes: Stdio, SSE and Streamable HTTP, and "supports OAuth 2.0 authentication for remote MCP servers using SSE or HTTP transports" | shell-capable | <https://geminicli.com/docs/tools/shell/>, <https://geminicli.com/docs/tools/mcp-server/>, <https://google-gemini.github.io/gemini-cli/docs/tools/mcp-server> (search excerpts) | `from documentation` |
| GitHub Copilot CLI | yes: "Copilot can perform tasks on your behalf, such as executing or modifying files, or running shell commands" | partial: "HTTP uses the Streamable HTTP transport", and remote servers take HTTP headers such as `Authorization: Bearer`. The fetched pages do not say that the CLI does the OAuth sign-in for a custom server. | shell-capable | <https://docs.github.com/en/copilot/concepts/copilot-surfaces/copilot-cli>, <https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers> (fetched) | `from documentation` |
| GitHub Copilot agent mode in Visual Studio / VS Code | `guess`: yes. The fetched page does not say whether agent mode runs terminal commands. | yes for Visual Studio: "If you are using a remote server with OAuth authentication, in the mcp.json file, click Auth". For VS Code, the page shows only a local server and points to the VS Code documentation. | shell-capable (`guess`) | <https://docs.github.com/en/copilot/how-tos/copilot-in-your-ide/customize-copilot/extend-copilot-with-tools-and-context/extend-copilot-chat-with-mcp> (fetched) | `from documentation` |
| Cursor | `guess`: yes. Cursor's terminal tool was not looked up. | yes: the transport table lists "Streamable HTTP … URL to an HTTP endpoint … OAuth" | shell-capable (`guess`) | <https://cursor.com/docs/mcp> (search excerpt) | `from documentation` |
| Claude (claude.ai, Claude Desktop) with custom connectors | no shell on the user's machine. Whether Claude's code-execution sandbox can reach a self-hosted server is a `guess`: probably not, for the same network reason as the next cell. | yes, with OAuth. By the support article's excerpts (in Italian, Portuguese and French, translated here), custom connectors connect to the server from Anthropic's cloud, not from the user's device, on claude.ai, Claude Desktop, Cowork and the mobile apps. So the server must be reachable from the public internet, and a server on a private company network, behind a VPN or a firewall does not connect. | MCP-only | <https://support.claude.com/ja/articles/11175166-remote-mcp%E3%82%92%E4%BD%BF%E7%94%A8%E3%81%97%E3%81%9F%E3%82%AB%E3%82%B9%E3%82%BF%E3%83%A0%E3%82%B3%E3%83%8D%E3%82%AF%E3%82%BF%E3%81%AE%E9%96%8B%E5%A7%8B> (search excerpts of this article in Italian, Portuguese, French and Japanese), <https://modelcontextprotocol.io/docs/2026-07-28/develop/connect-remote-servers> (fetched) | `from documentation` |
| ChatGPT with custom MCP servers | no shell on the user's machine. Whether ChatGPT's code execution can reach a self-hosted server is a `guess`: probably not. | yes: "an OAuth 2.1 flow that conforms to the MCP authorization spec". The server must be "reachable through a public HTTPS endpoint or Secure MCP Tunnel" that supports Streamable HTTP. | MCP-only | <https://developers.openai.com/plugins/deploy/connect-chatgpt>, <https://developers.openai.com/plugins/build/auth> (search excerpts) | `from documentation` |

The Source column shows how strong each row's evidence is. "(fetched)" pages were read in full with `web_fetch`.
"(search excerpt)" rows rest only on the short excerpts a web search returned, because `web_fetch` may not read those sites.

By the documentation, six of the eight named clients are shell-capable, two of them as a `guess`. Five of the six could publish
the way Walk 1 did. Codex CLI would first need a changed sandbox setting or the user's approval, because its default sandbox has no
network access. The two hosted chat clients are MCP-only. They can use
slidev-spot's search, read and visibility tools only if the server is reachable from the provider's cloud, or through OpenAI's tunnel
for ChatGPT. For a deck server that stays inside a company network, that is the larger obstacle. Publishing is not the only one.

### What the MCP specification says about size (FR-004, SC-003)

This server speaks the MCP revisions `2025-11-25`, `2025-06-18` and `2025-03-26` (`internal/mcp/server.go:37`). The newest revision on
modelcontextprotocol.io is `2026-07-28`. Pages read:

- Transports, 2025-11-25: <https://modelcontextprotocol.io/specification/2025-11-25/basic/transports>
- Streamable HTTP, 2026-07-28: <https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http>
- Tools, 2025-11-25: <https://modelcontextprotocol.io/specification/2025-11-25/server/tools>
- Tools, 2026-07-28: <https://modelcontextprotocol.io/specification/2026-07-28/server/tools>
- Schema reference, 2025-11-25 (`CallToolRequestParams`, content types): <https://modelcontextprotocol.io/specification/2025-11-25/schema>

None of these pages sets a size limit for a message, a request body, or a tool argument. For Streamable HTTP, the spec says only
that "Every JSON-RPC message sent from the client MUST be a new HTTP POST request to the MCP endpoint" and that "The body of the POST
request MUST be a single JSON-RPC request, notification, or response" (2025-11-25), with the same rule in 2026-07-28. A message can't be
split across several POSTs. The tool arguments are typed `arguments?: { [key: string]: unknown }` in `CallToolRequestParams`, so a tool
can take any JSON value. The spec has no binary or file type for arguments. Base64 appears only in results and resources:
`ImageContent.data`, `AudioContent.data` and `BlobResourceContents.blob` are "base64-encoded". A deck sent as a tool argument would
have to be a JSON string, for example base64 of a tarball, as measured above. The only length limits found are not about payloads:
tool names "SHOULD be between 1 and 128 characters", and a completion result's `values` "Must not exceed 100 items".

The spec sets no limit, so the limits that apply come from the server and from the model:

| Limit | Value | Source |
| --- | --- | --- |
| This server's `/mcp` request body cap | 65,536 bytes for the whole JSON-RPC message, so a little less for an argument | `internal/mcp/server.go:40`, under "Limits in the code" above |
| Model output tokens, Anthropic | Claude Haiku 5.5: "up to 128k output tokens". The comparison table on the same page also lists 128K "Max output" for Claude Fable 5.2 and Claude Opus 5.5. | <https://platform.claude.com/docs/en/models/haiku-5-5/overview> (search excerpt) |
| Model output tokens, OpenAI | GPT-5: "128,000 max output tokens". GPT-5 Chat, the snapshot once used in ChatGPT: "16,384 max output tokens" | <https://developers.openai.com/api/docs/models/gpt-5>, <https://developers.openai.com/api/docs/models/gpt-5-chat-latest> (search excerpts) |

The model limit matters only when a chat model has to write the deck into the tool call itself, as text it generates. A shell-capable
agent never does that: the CLI reads the files from disk and sends them in the multipart body of `POST /api/decks`.

### Does a deck fit in one tool call?

The base64 of each test deck's tarball was counted in tokens with OpenAI's `o200k_base` and `cl100k_base` encodings, using
`js-tiktoken` 1.0.21 from npm. The text was encoded in 65,536-character slices, so the totals can be off by a few tokens at the slice
borders. It was run on the same fresh unpack as "Sizes of the test decks", and the base64 lengths matched that table:

```console
$ node count.mjs
o200k_base sales-pitch chars=436996 tokens=297813 chars_per_token=1.47
o200k_base design-review chars=2585632 tokens=1764880 chars_per_token=1.47
o200k_base team-theme chars=429748 tokens=293308 chars_per_token=1.47
cl100k_base sales-pitch chars=436996 tokens=312816 chars_per_token=1.40
cl100k_base design-review chars=2585632 tokens=1853859 chars_per_token=1.39
cl100k_base team-theme chars=429748 tokens=308118 chars_per_token=1.39
```

That GPT-5 uses `o200k_base` is an inference: the model page does not name its tokenizer. Claude's tokenizer is not public. Assuming
about the same 1.4 to 1.5 characters per token for base64 is a `guess`.

| Deck | base64 bytes | ÷ 65,536-byte `/mcp` cap | `o200k_base` tokens | ÷ 128,000 output tokens | One tool call? |
| --- | ---: | ---: | ---: | ---: | --- |
| sales-pitch | 436,996 | 6.7× | 297,813 | 2.3× | no |
| design-review | 2,585,632 | 39.5× | 1,764,880 | 13.8× | no |
| team-theme | 429,748 | 6.6× | 293,308 | 2.3× | no |

None of the three test decks fits in one tool call, for two separate reasons. Each is several times this server's 64 KiB `/mcp` body
cap. Even with that cap raised, a chat model writing the base64 would need 2.3 to 13.8 times the largest documented output-token limit
above, and about 18 to 108 times GPT-5 Chat's 16,384. Splitting the deck into chunks of less than 64 KiB would take at least 7, 40 and 7
tool calls. Each chunk would still be base64 that the model writes out token by token: about 44,600 tokens per chunk at 1.47
characters per token. A further point is a `guess`: a chat model without code execution only has `slides.md` and cannot produce the
gzip bytes of a built `dist/` it never saw. The part a model can write, `slides.md` (486 to 1,311 bytes), would fit easily. But
slidev-spot takes a built SPA with its `slides.md`, and it does not build decks.

### Unit tests for this part

```console
$ make test
…
ok  	github.com/riita10069/slidev-spot/cmd/slidev-spot	0.049s
ok  	github.com/riita10069/slidev-spot/internal/appserver	(cached)
ok  	github.com/riita10069/slidev-spot/internal/auth	(cached)
ok  	github.com/riita10069/slidev-spot/internal/config	(cached)
ok  	github.com/riita10069/slidev-spot/internal/decks	(cached)
?   	github.com/riita10069/slidev-spot/internal/decks/filestest	[no test files]
ok  	github.com/riita10069/slidev-spot/internal/decksorigin	(cached)
ok  	github.com/riita10069/slidev-spot/internal/identity	(cached)
ok  	github.com/riita10069/slidev-spot/internal/mcp	(cached)
ok  	github.com/riita10069/slidev-spot/internal/oauth	(cached)
ok  	github.com/riita10069/slidev-spot/internal/oidc	(cached)
ok  	github.com/riita10069/slidev-spot/internal/store/postgres	(cached)
ok  	github.com/riita10069/slidev-spot/internal/store/s3	(cached)
ok  	github.com/riita10069/slidev-spot/internal/store/sqlite	(cached)
?   	github.com/riita10069/slidev-spot/internal/store/storetest	[no test files]
ok  	github.com/riita10069/slidev-spot/internal/usage	(cached)
?   	github.com/riita10069/slidev-spot/internal/web	[no test files]
…
 Test Files  32 passed (32)
      Tests  361 passed (361)
…
ℹ pass 89
ℹ fail 0
…
ℹ pass 99
ℹ fail 0
$ echo "exit $?"
exit 0
```

It was timed with `time make test`:

```text
real	0m38.390s
user	0m33.648s
sys	0m2.964s
```

Finished: `make test` is still green at `0faffde` with this document changed (14 Go packages `ok`, the UI's 361 tests, the CLI's 89
and the tools' 99 pass), in 38 s.

## Options (FR-005, SC-004)

This part compares what slidev-spot could do about publishing from an AI client. It rests on the walks and the documentation above. One
more thing was run for it, below: what a build on the server would need. A cell marked `guess` rests on neither. The constitution is
`.formica/constitution.md` (numbered lines 1 to 9), and the vision is `.formica/vision.md`.

### What a build on the server would need (measured)

Option (b1) below would need Slidev on the server, and option (f) in the client's sandbox. This measures what Slidev takes, in the same sandbox, in an empty
folder, with the newest `@slidev/cli` and the default theme from npm. Then it builds two of the test decks from a fresh unpack, with no
other package installed:

```console
$ cd /tmp/slbuild && npm init -y >/dev/null && time npm i --no-audit --no-fund @slidev/cli @slidev/theme-default
added 674 packages in 1m

real	1m9.671s
$ node -e 'console.log(require("./node_modules/@slidev/cli/package.json").version)'
53.2.1
$ du -sb node_modules; find node_modules -type f | wc -l
486176433	node_modules
26823
$ ls -l $(which node)
-rwxr-xr-x. 1 root root 126891984 Nov 11 00:39 /usr/local/bin/node
$ cd /tmp/sb-decks/team-theme && rm -rf dist && time /tmp/slbuild/node_modules/.bin/slidev build slides.md --out dist
…
✓ built in 2.40s

real	0m14.984s
$ echo "exit $?"
exit 0
$ cd /tmp/sb-decks/sales-pitch && grep -m1 '^theme' slides.md
theme: seriph
$ rm -rf dist && timeout 60 /tmp/slbuild/node_modules/.bin/slidev build slides.md --out dist </dev/null
The theme "@slidev/theme-seriph" was not found and cannot prompt for installation
$ echo "exit $?"
exit 1
$ cd /workspace && make -s image-size
22.0MB contents
```

So Slidev with one theme is 486,176,433 bytes in 26,823 files, plus a 126,891,984-byte Node binary. The sandbox has no docker, so
`make image-size` fell back to the size of the binary, with the screens embedded: 22.0 MB, which the Makefile's comment on `image-size` gives as
about all the image puts on top of distroless. The image itself was not measured. team-theme, whose theme is a folder in the deck, built in 15 s.
sales-pitch did not build: its theme `seriph` is an npm package that was not installed, so a build on the server needs each deck's
theme and addons from npm when it builds, or every one of them in the image. design-review also has its own Vue components in
`components/`, which a build runs. That a build on the server would make the image at least about 22 + 127 + 486 ≈ 635 MB, against about
22 MB plus distroless today, is an inference from these numbers, not a measured image.

### The options compared

"Who it helps" uses the walks and the classification above. The two groups are shell-capable clients (six of the eight named clients,
two of them a `guess`) and MCP-only clients (the two hosted chat clients). Constitution line 1 is one container with no required
outside service, 2 is that the decks stay as the user built them and slidev-spot neither builds nor rewrites them, 3 is the separate
decks origin, and 4 is one visibility rule for every door.

| Option | Who it helps | Constitution 1 | Constitution 2 | Constitution 3 | Constitution 4 | Vision non-goal 'サーバーで資料を build しない' | Auth it needs | What it adds to the code and the image |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| (a) An MCP tool that takes a deck already built elsewhere, as the base64 of a gzip tar of `dist/` and `slides.md` in a JSON argument | No client shown. Shell-capable clients already publish with the CLI (Walk 1). For MCP-only clients, each test deck's base64 is 6.6× to 39.5× the `/mcp` body cap and 2.3× to 13.8× the largest documented output-token limit ("Does a deck fit in one tool call?"). That a chat model without code execution has no built `dist/` to send is a `guess`. A client that has the built files and can run code to encode them is, by the classification, shell-capable. | Holds: still one container, no new service. A deck over 64 KiB needs one of two things. Either the 64 KiB `maxBody` goes up toward the 200,000,000-byte publish cap, and `/mcp` reads the whole body into memory (`io.ReadAll` at `internal/mcp/server.go:147`, while `POST /api/decks` streams to disk). Or the deck goes in chunks of less than 64 KiB, at least 7, 40 and 7 calls for the test decks, and `/mcp` is stateless (no `Mcp-Session-Id`, docs/reference.md:311), so the chunks need new staging state under `DATA_DIR` or in the database. | Holds: the author built the deck. | Holds if the tool goes through the same deck service as `POST /api/decks`, which serves the SPA from the decks origin. | Holds if the tool goes through the same deck service. It is one more door that publishes, so it needs the same visibility tests. | No conflict: the server does not build. | The existing OAuth access token for `/mcp` and the one scope, `decks` (docs/reference.md, OAuth for AI agents). Nothing new. | A new tool in `internal/mcp/tools.go` (the tool list is "a contract with the clients", `tools.go:68-69`). A base64 and gzip tar decode into the existing upload path (Go standard library, no new dependency). A raised `maxBody`, or a chunk table and migrations for SQLite and PostgreSQL. The image: no new package. |
| (b) Markdown-only publish, shown without a per-deck build: a tool or CLI flag that sends only `slides.md`, and either (b1) the server builds it, or (b2) a generic Slidev viewer in the image renders the Markdown in the browser | MCP-only clients, in part: each `slides.md` is 486 to 1,311 bytes and fits one tool call. The hosted clients still need the server to be reachable from the provider's cloud (classification). | (b1) Still one container, but a build needs npm for the deck's theme and addons (sales-pitch did not build without `@slidev/theme-seriph`). That is an outside service the server needs at publish time. (b2) Holds. | Contradicted. (b1): "slidev-spot は資料を build も書き換えもしない". (b2): "資料の正本は、利用者が置いた SPA と slides.md のままにする". The SPA shown would be slidev-spot's viewer, not one the author built. team-theme's `theme/` folder and design-review's `components/` are not in `slides.md`, so those decks would look different. | (b1) The build runs the deck's code on the server (design-review's Vue components, themes from npm). Line 3 is about the decks origin, so it still holds. Isolating that build is new work. (b2) Holds. | Holds if it goes through the same deck service. | (b1) Contradicted, word for word. (b2) No build, but it contradicts the vision's "資料は、手元で slidev build した SPA と、そのもとの slides.md を組で置きます" and "theme もアドオンも SPA の中にあるので、slidev-spot は資料の見た目に口を出しません". | The existing OAuth token and `decks` scope. Nothing new. | (b1) Node and Slidev in the image: 126,891,984 + 486,176,433 bytes measured above, against the 22.0 MB binary today. Also a build queue, time limits and network access to npm. (b2) A Slidev viewer that renders Markdown at run time, kept in step with Slidev's own syntax. Whether Slidev ships one was not looked up (`guess`: it does not), and its size was not measured. |
| (c) Do nothing in the code. README.md `## For AI clients` and README.ja.md `## AI から使う` say which kinds of clients can publish and what MCP-only users do instead | MCP-only users learn it before they try. Walk 2 found it out only from the `Unknown tool` error. Shell-capable clients: no change, they already publish (Walk 1). | Holds | Holds | Holds | Holds | No conflict | None new | Matched English and Japanese text in the two READMEs. The image is unchanged. |
| (d) An MCP tool that only returns the CLI command to run | A shell-capable agent that has slidev-spot as an MCP server but has not read the README. MCP-only clients cannot run what it returns. | Holds | Holds | Holds | Holds: it returns no deck. | No conflict | None new for the tool. The command also needs a personal `ssp_` token. To hand one out, the tool would have to make tokens through MCP, a new way to get a credential. Without that, the agent still gets one from Settings or `token create`, as in Walk 1. | One tool with fixed text in `internal/mcp/tools.go`. The image: no new package. |
| (e) An MCP tool that returns a short-lived upload URL, and the client POSTs the deck to it | A client that can send a multipart upload outside MCP, which is a shell or code execution. Shell-capable agents already have the CLI. That a hosted client's code execution can reach a self-hosted server is a `guess` (probably not, classification). | Holds, with new state: a table of one-time upload grants, with migrations for SQLite and PostgreSQL. | Holds: the author built the deck. | Holds if the URL is on the app origin, not the decks origin. | Holds if each grant carries its user and goes through the same deck service. | No conflict | A new kind of credential, carried in a URL. Today's tokens travel only in `Authorization` and are never logged (docs/reference.md, OAuth for AI agents), and a URL can end up in a proxy's log. | A new tool, a new upload endpoint and the grant table. The image: no new package. |
| (f) A hosted client's code execution calls `POST /api/decks` with the user's OAuth token | `guess`: none. Whether a hosted client gives its code-execution sandbox the connector's OAuth token, and network access to a self-hosted server, was not found in the documentation. That sandbox would also have to build the deck: Slidev is 486 MB and took 1 min 10 s to install above. Not walked. | Holds | Holds | Holds | Holds | No conflict | `/api` already takes an OAuth access token issued without `resource` or for `PUBLIC_URL/api` (`internal/appserver/api.go:151-167`, `internal/oauth/service.go:132`). The integration test `TestMCP` publishes a deck with one (`test/integration/mcp_test.go:349-353`), and it passes in `make test-integration` below. | Nothing on the server. |

### Recommendation (FR-006)

**(c): change no code, and say in both READMEs which kinds of clients can publish and what MCP-only users do instead.** It is the
smallest change, and the evidence gives no reason for a larger one:

- A client that can run a shell can already publish with the CLI. Walk 1 showed it for one stand-in shell agent: with a personal token
  made with the binary directly (the sandbox has no docker for the README's `docker exec`), the README's `publish .` built and published
  team-theme. By the documentation, six of the eight named clients can run a shell (two of them a `guess`), and nothing was run for
  them. Codex CLI would first need a changed sandbox setting or the user's approval, because its default sandbox has no network access.
- The only clients that cannot publish are MCP-only. (a), (d), (e) and (f) do not help them. A deck does not fit in what a chat
  model can write into tool calls: 2.3× to 13.8× the largest documented output-token limit for the test decks, counted with
  `o200k_base` as a stand-in for the chat models' tokenizers (an inference for GPT-5, a `guess` for Claude). That the model has no
  built SPA to send is a `guess`. (d) and (e) hand the work to a shell or to code execution, and a shell-capable agent already
  has the CLI.
- Only (b) would let an MCP-only client publish, and it needs a build on the server or a viewer for decks their author did not
  build. (b1) contradicts constitution line 2 ("slidev-spot は資料を build も書き換えもしない") and the vision's non-goal "サーバーで資料を
  build しない". (b2) contradicts constitution line 2 ("資料の正本は、利用者が置いた SPA と slides.md のままにする"). No evidence found
  here says those lines are wrong. The measurement above points the other way. A build on the server needs about 486 MB of Slidev and
  a 127 MB Node binary next to today's 22.0 MB binary, and npm at publish time for themes such as `seriph`. Decks with their own theme folder or
  Vue components would not look the same in a generic viewer.
- For the two hosted MCP-only clients, publishing is not the first obstacle. By their documentation, they reach a custom MCP server
  from the provider's cloud, or for ChatGPT through OpenAI's tunnel, so a deck server inside a company network is out of their reach.
  No publish tool changes that.
- Constitution line 5 and the tenets' "迷ったら足さない": the same result is already possible with the CLI.

(c) does not fix what Walk 1 found about MCP: an agent with only a personal `ssp_` token gets `401` on `/mcp`, and getting an
OAuth token needs a person to sign in and allow the client in a browser. That is how docs/reference.md describes `/mcp`, and this report
does not change it.

(c) also leaves a gap against slidev-spot's own tenets. They say "置くのも読むのも AI です" and "AI が人の手を借りずに、置き、探し、ページを
引用し、見せる範囲を変えられることを、どの機能でも崩しません". With (c), an AI that only speaks MCP still cannot publish by itself: a person
or a shell-capable agent publishes for it. The tenets' Evaluation measures that line with "AI が CLI で資料を置き、MCP で探して", so the
measure itself puts publishing on the CLI, and the walks meet it for a shell agent. This report recommends accepting the gap for MCP-only
clients, because closing it needs (b), which contradicts constitution line 2. Whether to accept it is for a human to decide on #74.

FR-009 asks for the follow-up issue text only when the recommendation is a build option. (c) is not one, so this report has no such
text, and no issue was written or opened.

The README change for (c) is in this commit. It is one paragraph under the first line of README.md `## For AI clients` and one under
the first line of README.ja.md `## AI から使う`, with the same meaning. It adds no heading, code block or link.

### Checks for this part (SC-006)

Run at `8c3508b` with this report's changes and the README change, with the rig's PostgreSQL and S3-compatible test services
(`TEST_DATABASE_URL` and `TEST_S3_*` from the rig):

```console
$ time make test; echo "exit $?"
…
ok  	github.com/riita10069/slidev-spot/cmd/slidev-spot	0.571s
…
 Test Files  32 passed (32)
      Tests  361 passed (361)
…
ℹ pass 89
ℹ fail 0
…
ℹ pass 99
ℹ fail 0
real	0m50.027s
exit 0
$ time make storybook; echo "exit $?"
…
└  Storybook build completed successfully
real	0m2.823s
exit 0
$ python3 -c "import json;print(len(json.load(open('ui/storybook-static/index.json'))['entries']))"
300
$ time make test-integration; echo "exit $?"
…
ok  	github.com/riita10069/slidev-spot/test/integration	12.174s
== integration sqlite/volume: 13 s
…
ok  	github.com/riita10069/slidev-spot/test/integration	12.774s
== integration postgres/volume: 13 s
…
ok  	github.com/riita10069/slidev-spot/test/integration	12.428s
== integration sqlite/s3: 13 s
…
ok  	github.com/riita10069/slidev-spot/test/integration	12.596s
== integration postgres/s3: 13 s
…
ok  	github.com/riita10069/slidev-spot/internal/store/postgres	6.064s
== PostgreSQL store: 6 s
…
ok  	github.com/riita10069/slidev-spot/internal/store/s3	0.034s
== S3 deck files: 1 s
real	1m1.348s
exit 0
$ cd test/e2e && node tools/readme-check.ts; echo "exit $?"
exit 0
$ cd /workspace && go test -count=1 -tags integration -run '^TestMCP$' -v ./test/integration/... | grep -E '^(--- |ok)'
--- PASS: TestMCP (1.69s)
ok  	github.com/riita10069/slidev-spot/test/integration	1.695s
```

Finished: all three exited `0`. `make test`: 14 Go packages `ok`, the UI's 361 tests, the CLI's 89 and the tools' 99 pass, in 50 s.
`make storybook` built 300 index entries in 2.8 s. `make test-integration` passed all four combinations and the PostgreSQL and S3 store
tests in 61 s. `TestMCP`, which publishes with an OAuth token on `POST /api/decks` (option (f)), passes on its own too.
`node tools/readme-check.ts`, which checks the two READMEs' headings, code blocks and links, printed nothing and exited `0` with the
README change.

## Appendix: proposed text for the rig's `manual/ai-agent.md`

The rig's playbook is in `.formica/`, which the builder does not edit. This is the text proposed for a human to add to
`manual/ai-agent.md`, after its five steps. It repeats both walks above. It uses Chika for Walk 1, because the playbook's `token.mjs`
cannot get an MCP token for the local admin (Walk 1). It uses the playbook's probes `publish` and `mcp-as`. Like that
file, it has numbered steps, says what to record and what counts as a failure.

Steps 2 to 6 and step 9 were run once as written, at `8c3508b` with this report's changes, on the rig's running product, with
`BASE=http://127.0.0.1:3000`. The token is cut to its prefix, and long answers are cut where a line says `…`:

```console
$ MCP_USER=u-chika node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE tools/list; echo "exit $?"
search_decks
read_deck
set_visibility
exit 0
$ T=$(bin/slidev-spot token create --user chika@example.com --name walk1 --sso); echo "exit $? ${T:0:4}…"
exit 0 ssp_…
$ cd /tmp/w1/team-theme && ls
dist
slides.md
theme
$ export SLIDEV_SPOT_URL=http://localhost:3000 SLIDEV_SPOT_TOKEN=$T
$ time (timeout 500 npx http://localhost:3000/cli/slidev-spot.tgz publish . 2>&1 | tail -3; echo "exit ${PIPESTATUS[0]}")
✓ built in 1.84s
slidev-spot: published "四半期の振り返り" as the new deck team-theme (version 1)
http://127.0.0.1:3000/decks/5eb9dff8f8e3ce7f
exit 0

real	0m7.695s
$ npx http://localhost:3000/cli/slidev-spot.tgz search 振り返り; echo "exit $?"
四半期の振り返り [quarterly, 振り返り, team]
  http://127.0.0.1:3000/decks/5eb9dff8f8e3ce7f
  四半期の振り返り 2026 Q3 · Quarterly review よかったこと 障害の数が半分になった 新しい人が二週間で一人立ちした 次にやること 夜間の当番を減らす 設計レビューを週一にする
exit 0
$ export MCP_USER=u-chika
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE search_decks '{"query":"振り返り"}'; echo "exit $?"
{"decks":[{"id":"5eb9dff8f8e3ce7f","title":"四半期の振り返り","tags":["quarterly","振り返り","team"],"url":"http://127.0.0.1:3000/decks/5eb9dff8f8e3ce7f",…}],"more":false}
exit 0
$ node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE read_deck '{"deck_id":"5eb9dff8f8e3ce7f","from_page":1,"to_page":2}' | cut -c1-200; echo "exit ${PIPESTATUS[0]}"
{"id":"5eb9dff8f8e3ce7f","title":"四半期の振り返り","url":"http://127.0.0.1:3000/decks/5eb9dff8f8e3ce7f","page_count":3,"pages":[{"page":1,"url":"http://127.0.0.1:3000/decks/5eb9dff8f8e3ce7f/1
exit 0
$ unset MCP_USER; MCP_TOKEN=ssp_… node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE tools/list; echo "exit $?"
initialize: HTTP 401 {"error":"invalid_token","error_description":"The access token is malformed, expired or revoked, or not for this server. Authorize again."}

exit 1
$ MCP_USER=u-aiko node $FORMICA_PLAYBOOK/mcp/call.mjs $BASE publish_deck '{"name":"sales-pitch"}'; echo "exit $?"
tools/call: Unknown tool. The tools are search_decks, read_deck and set_visibility.
exit 1
```

The output was what the steps expect. The publish took 7.7 s here, not Walk 1's 1 min 38 s. That npm's cache was warm from the
Slidev measurement above is the likely reason, an inference. The `read_deck` answer was cut to 200 characters by `cut`, so only the
first page's URL shows above. Steps 7, 8 and 10 were not run again here: Walk 2 above ran them. Step 11 checks the README change of this
commit.

````markdown
## 二つの AI の client で、置けるかどうかを確かめる

シェルを動かせる agent と、MCP しか話せない client の二つを歩き、README の `## For AI clients` と `## AI から使う` に書かれたとおりに置けるか、置けないかを確かめる。どちらも、README と違う振る舞いを落ちとする。README に書かれた制約は、そのとおりなら落ちとしない。

### シェルを動かせる agent

1. `data/decks` を新しい directory に展開し、team-theme の資料の directory に入る。`package.json` が無く、`slides.md` と `theme/` と `dist/` があることを記録する。
2. Chika として一度 `mcp-as u-chika tools/list` を呼び、SSO の利用者を作る。作業ツリーの `bin/slidev-spot token create --user chika@example.com --name walk1 --sso` で個人の API token を作る。token は `ssp_` までだけを記録する。
3. README の `### Publishing with the CLI` のとおりに、`SLIDEV_SPOT_URL` と `SLIDEV_SPOT_TOKEN` を決め、`npx <本体の URL>/cli/slidev-spot.tgz publish .` を `--prebuilt` を付けずに流す。終了コード、全体の秒数、build の秒数、標準出力の最後の行を記録する。終了コードが 0 でないか、最後の行が資料の URL だけでなければ落ちとする。
4. 同じ CLI で `search 振り返り` を流し、置いた資料の題と URL が出ることを見る。出なければ落ちとする。
5. `mcp-as u-chika search_decks '{"query":"振り返り"}'` と、見つけた資料の `read_deck` の 1 ページ目から 2 ページ目を呼び、MCP からも同じ資料が見つかり、ページの URL が付くことを見る。見つからなければ落ちとする。
6. 個人の token のまま MCP を呼ぶ (`MCP_TOKEN=<ssp_ の token> mcp/call.mjs <本体の URL> tools/list`)。`401` と `invalid_token` が返ることを記録する。docs/reference.md のとおりなので落ちとしない。`/mcp` の OAuth には人がブラウザでログインして許可する手順が要ることも、そのまま記録する。

### MCP しか話せない client

7. 準備として、`publish u-aiko sales-pitch` で Aiko の資料を一つ置く。これは client がしたことではないと記録する。
8. `mcp-as u-aiko tools/list` を呼び、tool の名前を記録する。資料を置く tool も、ファイルを受け取る引数も無いことを見る。
9. 置くつもりで、`mcp-as u-aiko publish_deck '{"name":"sales-pitch"}'` を呼ぶ。断られ、その誤りが今ある tool の名前を挙げることを見る。名前を挙げなければ落ちとする。置けてしまったら、README と違うので落ちとする。
10. `mcp-as u-aiko search_decks '{"query":"導入","tag":"sales"}'` で探し、`read_deck` で 2 ページ目を読み、その文とページの URL を引用する。`set_visibility` で everyone のグループにだけ見せる範囲に変える。どれかができなければ落ちとする。
11. README の `## For AI clients` と `## AI から使う` が、MCP しか話せない client は置けないことと、代わりに CLI で置いてから MCP で探して読むことを、英語と日本語で同じに書いているかを見る。書いていなければ落ちとする。

### 記録すること

- 歩いた commit、Node と npm の版、それぞれの命令の終了コード。
- 三つの資料の `dist/` と `slides.md` の file の数と bytes、その `tar -cz` の bytes と、その base64 の bytes。`/mcp` の 64 KiB の上限の何倍かを添える。
- どこかで人に聞かないと進めなかった所と、tool の説明だけでは引数を決められなかった所。README に書かれていない所で人が要ったら落ちとする。
````
