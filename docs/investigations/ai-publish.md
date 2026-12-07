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
