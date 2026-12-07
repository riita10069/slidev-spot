# slidev-spot CLI

[English](#english) · [日本語](#日本語)

## English

The command-line client of [slidev-spot](https://github.com/riita10069/slidev-spot), the place to put Slidev decks and show them only to the people who may see them.
It publishes a Slidev deck (its `slides.md` and the SPA built from it) to a slidev-spot server and searches the decks you can see.
It needs Node.js 22 or later and has no runtime dependencies.

Every slidev-spot server also serves its own copy of this CLI at `/cli/slidev-spot.tgz`, which always matches that server:

```sh
npx https://spot.example.com/cli/slidev-spot.tgz publish .
```

### Commands

- `publish <dir>` runs `slidev build` in `<dir>` and uploads `<dir>/dist` with `<dir>/slides.md`; `--prebuilt <dist>` uploads an already built SPA instead, and `--name <name>` names the deck (default: the name of `<dir>`). Publishing again under the same name adds a version. Without `--prebuilt` it needs Slidev: the deck's own install in `<dir>`, or else `npx` fetches `@slidev/cli` and the deck's theme from the npm registry.
- `search [<words>...] [--tag <tag>]` lists the decks you can see that contain every word and, with `--tag`, have that tag.
- `delete <deck> [--yes]` deletes one of your decks with all its versions, share links and views; it cannot be undone. `<deck>` is the deck's id or the address of its page (`<url>/decks/<id>`). On a terminal it names the deck and asks first; with no terminal, or with `--json`, it asks nothing and needs `--yes` (`-y`). It needs an API token from the Settings screen: an OAuth access token cannot delete.
- `--json` prints one JSON object on standard output; `-h` shows the help.

### Configuration

| Variable | Option | Meaning |
|---|---|---|
| `SLIDEV_SPOT_URL` | `--url` | The server, for example `https://spot.example.com`. |
| `SLIDEV_SPOT_TOKEN` | `--token` | An API token from the server's Settings screen, or an OAuth access token of the server issued without `resource` or for `<url>/api` (not one for `<url>/mcp` alone). |

The server, its configuration and its MCP endpoint are described in the [repository](https://github.com/riita10069/slidev-spot).

## 日本語

[slidev-spot](https://github.com/riita10069/slidev-spot) のコマンドラインのクライアントです。slidev-spot は Slidev の資料を置き、見せてよい人にだけ見せる場です。
Slidev の資料（`slides.md` と、そこから build した SPA）を slidev-spot のサーバーに置き、見られる資料を探します。
Node.js 22 以降で動き、実行時の依存はありません。

どの slidev-spot のサーバーも、そのサーバーにいつも合うこの CLI を `/cli/slidev-spot.tgz` で配っています：

```sh
npx https://spot.example.com/cli/slidev-spot.tgz publish .
```

### コマンド

- `publish <dir>` は `<dir>` で `slidev build` を動かし、`<dir>/dist` を `<dir>/slides.md` と一緒に置きます。`--prebuilt <dist>` なら build 済みの SPA をそのまま置き、`--name <name>` で資料の名前を決めます（既定は `<dir>` の名前）。同じ名前でもう一度置くと版が増えます。`--prebuilt` が無いときは Slidev が要ります。`<dir>` に入っている資料自身の Slidev か、無ければ `npx` が `@slidev/cli` と資料のテーマを npm の registry から取ってきます。
- `search [<words>...] [--tag <tag>]` は、見られる資料のうち、どの語も含み、`--tag` があればそのタグの付いたものを並べます。
- `delete <deck> [--yes]` は、あなたの資料を一つ、すべての版、共有リンク、閲覧の記録ごと消します。元には戻せません。`<deck>` は資料の id か、資料のページのアドレス（`<url>/decks/<id>`）です。端末では資料を示して先に確かめます。端末が無いときと `--json` のときは何も聞かないので、`--yes`（`-y`）が要ります。設定画面で作る API トークンが要り、OAuth のアクセストークンでは消せません。
- `--json` は標準出力に JSON を一つ出します。`-h` で使い方を出します。

### 設定

| 変数 | オプション | 意味 |
|---|---|---|
| `SLIDEV_SPOT_URL` | `--url` | サーバー。たとえば `https://spot.example.com`。 |
| `SLIDEV_SPOT_TOKEN` | `--token` | サーバーの設定画面で作る API トークンか、そのサーバーが `resource` なしか `<url>/api` 向けに出した OAuth のアクセストークン（`<url>/mcp` だけ向けのものは使えません）。 |

サーバーとその設定、MCP の入り口は[リポジトリ](https://github.com/riita10069/slidev-spot)に書いてあります。
