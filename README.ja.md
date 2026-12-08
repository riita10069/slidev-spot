[English](README.md) · **日本語**

# slidev-spot

Slidev の資料を、チームの中で置き、探し、見せるための場です。一つのコンテナで、自分のところで動かします。

<img src="docs/assets/badge-release.svg" alt="release: v0.3.0"> <img src="docs/assets/badge-license.svg" alt="license: Apache-2.0"> <img src="docs/assets/badge-image.svg" alt="image: ghcr.io/riita10069/slidev-spot">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-list-ja-dark.webp">
  <img src="docs/assets/hero-list-ja-light.webp" alt="slidev-spot のホーム画面：検索の欄と、題・更新日・タグの付いた三枚の資料のカード">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-deck-ja-dark.webp">
  <img src="docs/assets/hero-deck-ja-light.webp" alt="slidev-spot で開いた資料：build したままの Slidev のスライドが題の下に収まり、共有と全画面のボタンが並ぶ">
</picture>

資料は、手元で `slidev build` した SPA と、そのもとの `slides.md` の組です。
slidev-spot はその組をそのまま置いて見せます。資料を build も書き換えもしません。

<img src="docs/assets/demo-ja.webp" alt="動くデモ：ターミナルで slidev-spot が配る CLI が資料を置いて URL を出し、続けてアプリの一覧に新しい資料が現れ、開いてスライドを二枚めくる">

## できること

### ログイン

ユーザー名とパスワードか、OpenID Connect の ID プロバイダーでのシングルサインオンでログインします。ID プロバイダーのグループもついてきます。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/signin-ja-dark.webp">
  <img src="docs/assets/signin-ja-light.webp" alt="ログインの画面：ユーザー名とパスワードの欄の上に、SSO でログインのボタンがある">
</picture>

### 置く

資料のフォルダで一つのコマンドを打つと、資料を build し、SPA を `slides.md` と一緒に上げます。打つ行は設定の画面にあり、そのままコピーできます。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/publish-ja-dark.webp">
  <img src="docs/assets/publish-ja-light.webp" alt="設定の、ターミナルから置く：サーバーの URL とトークンを決めて CLI を動かす三つのコマンドが、それぞれコピーのボタン付きで並ぶ">
</picture>

### 見る

どの資料も、テーマも Vue の部品も含めて build したままの見た目で、別の origin から見せます。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/view-ja-dark.webp">
  <img src="docs/assets/view-ja-light.webp" alt="同僚の資料を二枚目のスライドで開いたところ：暗い色の Mermaid のシーケンス図と、全画面のボタン">
</picture>

### 探す

題、どのスライドの本文も、タグも、日本語を含めて探せます。アプリでも CLI でも MCP でも同じです。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/search-ja-dark.webp">
  <img src="docs/assets/search-ja-light.webp" alt="ホーム画面で cache を探したところ：当たった箇所の前後の文とタグを載せた一枚の資料のカード">
</picture>

### 見せる範囲と共有リンク

自分だけ、自分のグループ、ログインした全員、公開のどれかを選べます。期限の付いたリンクは、一つの版か、いつも最新の版を見せます。
持ち主は、資料のページの **資料を削除** から、一度確かめるだけで資料を削除することもできます。すべての版、共有リンク、閲覧の数もいっしょに消え、元には戻せません。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/share-ja-dark.webp">
  <img src="docs/assets/share-ja-light.webp" alt="共有の画面：見せる範囲の四つの段階で sales のグループに印が付き、新しい共有リンクとコピーのボタンがある">
</picture>

### 版

もう一度置くと版が一つ増えます。前の版はどれも見られて、戻すこともできます。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/versions-ja-dark.webp">
  <img src="docs/assets/versions-ja-light.webp" alt="資料の下の版の一覧：最新の印が付いた版 2 と版 1 が、それぞれ日付と置いた人と並ぶ">
</picture>

### 閲覧の統計

資料の持ち主は、資料が開かれた回数を、直近 30 日の日ごとと、最近開かれた記録で見られます。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/stats-ja-dark.webp">
  <img src="docs/assets/stats-ja-light.webp" alt="閲覧の欄：これまでに 20 回開かれ、直近 30 日の日ごとの回数の棒グラフと、最近開いた人と版が並ぶ">
</picture>

### AI のための MCP

AI アシスタントは OAuth でログインし、あなたが見られる資料を、あなたとして探し、読み、共有します。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/mcp-ja-dark.webp">
  <img src="docs/assets/mcp-ja-light.webp" alt="設定の、MCP クライアント：クライアントにコピーする MCP サーバーの URL と、許可したクライアントとして並ぶ Claude と、その無効にするボタン">
</picture>

### 管理者が見る利用状況

管理の画面の **利用状況** のタブは、資料が置かれ、開かれ、探され、共有され、版を戻され、削除された回数を、週ごとに、どの入り口から来たかと一緒に数えます。週ごとに、置かれた資料、開かれた回数、AI クライアントの割合、操作の合計を並べ、操作のあった週を押すと、その週の操作を種類ごとに、画面・CLI・MCP に分けて見られます。

- **数えるもの**：置く（新しい資料か新しい版）、開く、探す、見せる範囲か共有リンクを変える、版を戻す、資料を削除する。どれも成功したときに一回ずつ数えます。
- **入り口**：サーバーが確かめた資格で決め、クライアントの申告では決めません。`/mcp` へのものはどれも MCP で、`/api` への OAuth のアクセストークンも MCP です。個人の `ssp_` トークンは CLI です。ログインの cookie、アプリの中で資料の origin から見せた資料、共有リンクは画面です。
- **残さないもの**：ユーザー、資料の ID、題、検索した言葉、IP アドレス。残すのは、ISO の週（UTC）、操作の種類、入り口ごとの回数だけです。
- **AI クライアントの割合**：その週の操作のうち、CLI と MCP から来たものの割合です。操作の無い週には割合がありません。

管理者は同じ数を `GET /api/admin/kpis` でも読めます。週ごとの `decksPublished`、`decksOpened`、`aiClientOperationShare`（`ai_client_operation_share` の KPI）として返ります。リファレンスの [Usage counts](docs/reference.md#usage-counts) を見てください。回数はできる限り数えたもので、少しだけ少なく出ることがあります。

## 資料が Markdown である理由

スライドは今、Markdown で書かれ、その多くを AI が書くようになりました。Slidev の資料は、人かエージェントが書き、diff でレビューし、
小さな Web アプリに build する `slides.md` です。slidev-spot は、そうした資料を置き、見てよい人に見せるための場で、
あいだに何も挟みません。

- **見る人が見るのは、あなたが build した SPA です。** テーマも addon も部品も build の中にあるので、資料の見た目に slidev-spot は口を出しません。
- **探し、読むのは Markdown です。** build の隣にある `slides.md` を、検索の索引も、CLI も、AI のクライアントもページごとに読みます。
- **AI は一人目の利用者です。** エージェントは、あなたと同じ CLI で資料を置き、MCP で資料を探し、引用し、共有します。人がそのためにクリックすることはありません。

あえてしないこと：

- **build しません。** サーバーは `slidev build` を動かしません。資料は、置く人の機械で build します。
- **書き換えません。** ファイルは上げられたとおりに一バイトも変えずに置いて配ります。資料の origin が足すのはヘッダだけで、中身は足しません。
- **ほかの形式は扱いません。** PowerPoint、Keynote、PDF の取り込みも PDF への書き出しもありません。ブラウザの中のエディタもありません。

## 仕組み

origin は二つです。本体と、資料の SPA を配る資料の origin です。資料には置いた人の JavaScript が入っているので、
本体の cookie と API のあるところでは決して動かしません。

```mermaid
flowchart LR
  viewer(["ブラウザ"])
  subgraph app["本体の origin: PUBLIC_URL、ポート 3000"]
    ui["画面と /api<br/>セッション cookie (host-only)"]
  end
  subgraph decks["資料の origin: DECKS_URL、ポート 3001"]
    spa["資料の SPA<br/>置いた人の JavaScript"]
  end
  viewer -->|"ログインし、資料を開く"| ui
  ui -->|"一つの版への署名付きの許可を持つ iframe"| spa
  spa -.-x|"fetch /api: 403 で断る。cookie も CORS も無い"| ui
```

`slidev build` から見る人までの、一回の置き方：

```mermaid
sequenceDiagram
  participant You as あなたか AI エージェント
  participant CLI as /cli/slidev-spot.tgz の CLI
  participant App as 本体の origin
  participant Decks as 資料の origin
  participant Viewer as 見る人
  You->>CLI: publish .
  CLI->>CLI: slidev build、dist/ と slides.md
  CLI->>App: トークンを付けて POST /api/decks
  App-->>CLI: 資料の URL と版 n
  Viewer->>App: /decks/{id} を開く
  App-->>Viewer: ページと、60 秒の許可を付けた frame の URL
  Viewer->>Decks: GET /?spot_grant=...
  Decks-->>Viewer: 見てよい人なら、build したままの SPA
```

## 誰に何が見えるか

資料は `private` で始まり、もう一度置いても見せる範囲は変わりません。持ち主が **共有**、API、MCP で決めます。

| 見せる範囲 | あなた（持ち主） | 資料のグループのメンバー | ログインした全員 | ログインしていない人 |
|---|---|---|---|---|
| `private`（既定） | 見える | 見えない | 見えない | 見えない |
| `groups` | 見える | 見える | 見えない | 見えない |
| `signed_in` | 見える | 見える | 見える | 見えない |
| `public` | 見える | 見える | 見える | 見える |
| 共有リンク（どの段階でも） | 見える | リンクを持つ人 | リンクを持つ人 | リンクを持つ人 |

- `groups` は、あなたが入っているグループと共有します。グループを抜けたメンバーは、次のリクエストから資料を見られなくなります。
- 共有リンク（`/s/<token>`）は、一つの資料を、一つの版に留めて、またはいつも最新の版で、見るためだけに見せます。期限
  （1 時間から 90 日、既定は 7 日）が切れるか、持ち主が取り消すまで使えます。
- 管理者はユーザーとグループを管理します。ほかの人の資料は見えません。
- 決まりはどこでも同じです。アプリ、API、CLI、MCP、資料の origin のどこでも、見られない資料は無い資料とまったく同じに答えるので、
  あるかどうかさえ漏れません。

## すぐに動かす

Docker と、CLI のための Node.js 22 以降が要ります。

1. 出してある image で slidev-spot を起動します：

   ```sh
   docker run -d --name slidev-spot -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v slidev-spot-data:/data -e PUBLIC_URL=http://localhost:3000 -e DECKS_URL=http://localhost:3001 -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=choose-a-password ghcr.io/riita10069/slidev-spot:0.3.0
   ```

   port はこのマシンの中にだけ開きます。ほかのマシンに見せるときは、開く port を広げずに、このマシンの上で前にリバースプロキシを置きます
   （[リバースプロキシの後ろで](#リバースプロキシの後ろで) を見てください）。

   開発に加わる人は、代わりに checkout から image を build できます：

   ```sh
   git clone https://github.com/riita10069/slidev-spot.git
   cd slidev-spot
   docker build -t slidev-spot .
   docker run -d --name slidev-spot -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v slidev-spot-data:/data -e PUBLIC_URL=http://localhost:3000 -e DECKS_URL=http://localhost:3001 -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=choose-a-password slidev-spot
   ```

   パスワードは自分で決めます（8〜72 バイト）。データベースに管理者がいない最初の起動で、slidev-spot は `ADMIN_USERNAME` と
   `ADMIN_PASSWORD` の管理者を作ります。どちらかが無ければ、足りない変数をログに出して止まります。管理者ができたあとは読まないので、
   変えてもアカウントを上書きしません。サーバーがリクエストを受け付けるようになると、`GET /healthz` が `200 ok` を返します。

2. http://localhost:3000 に `admin` でログインします（`PUBLIC_URL` そのものを開きます。`http://127.0.0.1:3000` は別の origin なので、ログインを断られます）。

3. CLI のための API トークンを作ります。ここではコマンドラインで作ります（**設定 → API トークン** で作ってから `export SLIDEV_SPOT_TOKEN=<the token>` としてもかまいません）：

   ```sh
   export SLIDEV_SPOT_URL=http://localhost:3000
   export SLIDEV_SPOT_TOKEN="$(docker exec slidev-spot /slidev-spot token create --user admin --name cli)"
   ```

4. 小さな資料を書きます：

   ```sh
   mkdir my-first-deck && cd my-first-deck
   cat > slides.md <<'EOF'
   ---
   title: My first deck
   tags: [demo]
   ---

   # My first deck

   Published with slidev-spot

   ---

   # Second slide

   Written in Markdown, shown as built
   EOF
   ```

5. サーバーが配る CLI で置きます：

   ```sh
   npx http://localhost:3000/cli/slidev-spot.tgz publish .
   ```

   最初に置くときは、CLI と `@slidev/cli` と資料のテーマを npm の registry から取ってきます。npm の cache が空のときは二分ほどかかりました。そのあとは npx が cache します。

6. 出てきた URL（`http://localhost:3000/decks/<id>`）を開きます。資料は `private` です。**共有** で、自分のグループ、ログインした全員、または公開にするか、共有リンクを作ります。

image は `gcr.io/distroless/static-debian12:nonroot`（uid 65532）の上の一つのプロセスです。shell も、動くときの Node もありません。
既定では、持っているもの（SQLite のデータベースと資料のファイル）はすべて `/data` の volume にあり、ほかには何も要りません。データベースのサーバーも
object storage も要りません。`DATABASE_URL` でデータを PostgreSQL に、`S3_*` の変数で資料のファイルを S3 互換の bucket に移せます
（[PostgreSQL and S3-compatible storage](docs/reference.md#postgresql-and-s3-compatible-storage) を見てください）。どちらも選んだときだけ使い、互いに独立しています。

## シングルサインオン (OIDC)

三つの `OIDC_*` の変数を決めると、ログインの画面のパスワードの欄の上に **SSO でログイン** のボタンが出ます：

```sh
docker run -d --name slidev-spot -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v slidev-spot-data:/data -e PUBLIC_URL=http://localhost:3000 -e DECKS_URL=http://localhost:3001 -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=choose-a-password -e OIDC_ISSUER=https://idp.example.com -e OIDC_CLIENT_ID=slidev-spot -e OIDC_CLIENT_SECRET=the-client-secret slidev-spot
```

三つの `OIDC_*` の変数は一緒にシングルサインオンを有効にします。三つとも決めるか、どれも決めないかです。一部だけのときは、slidev-spot は
足りない変数を一行のログに出し、起動せずに止まります。`OIDC_ISSUER` が `http` か `https` の絶対 URL でないときも同じです。
ID プロバイダーに問い合わせるのは誰かがログインするときだけなので、ID プロバイダーが落ちていても起動は止まりません。
そのときは SSO のボタンが ID プロバイダーに届かないことを伝え、パスワードでのログインはそのまま使えます。
ID プロバイダーには、authorization code flow の confidential client を、次のとおりに登録します：

- redirect URI はちょうど `$PUBLIC_URL/auth/oidc/callback`（たとえば `https://slides.example.com/auth/oidc/callback`）。
- scope は `openid profile email groups`。グループも受け取るなら、ID トークンに `groups` の claim（グループ名の配列）を入れます。
- ID トークンは RS256 で署名します（ほかのアルゴリズムは断ります）。client secret は HTTP Basic（`client_secret_basic`）で送ります。
  ID プロバイダーが `client_secret_post` しか使えないときは form の body で送ります。

PKCE（`S256`）、`state`、`nonce` はいつも使います。issuer が `https` なら、その discovery document の authorization、token、JWKS の endpoint も
`https` でなければなりません。

- SSO のアカウントは、ID プロバイダーの issuer とトークンの `sub` で見つけます。ユーザー名は `preferred_username`、無ければ `email`、それも無ければ `sub` です。
- `groups` の claim（名前の配列）はログインのたびに読みます。名前ごとにグループになり、無ければ作られ、ユーザーはそこに入ります。claim に
  名前が無くなった ID プロバイダーのグループからは抜けます。これらのグループは管理の画面で **IdP から** の印が付き、そこでも管理の API でも
  書き換えられません。誰が入るかは ID プロバイダーが決めます。管理者が作ったグループは、名前が同じでも別のもので、管理者は SSO のユーザーもそこに入れられます。
- SSO のユーザーの役割はいつも `user` です。管理者の権限はローカルのアカウントに残り、ローカルのアカウントは ID プロバイダーが落ちていてもパスワードでログインできます。

ログイン、セッション、SSO のアカウントについてのほかのことは、[reference](docs/reference.md#signing-in) にあります。

## 資料の origin を別の origin にする理由

資料の SPA には、上げた人の書いた JavaScript が入っています。だから本体の origin では決して動かしません。
資料の origin（`DECKS_URL`）は本体（`PUBLIC_URL`）と別の origin で、二つが同じ origin を指すとサーバーは起動しません。
すると、ブラウザの same-origin policy によって、資料のコードは本体のページも API の応答も読めません。セッション cookie は host-only で
`HttpOnly` で、本体は資料から来たリクエストを断るので、資料の script はセッションを読むことも、見ている人になりすますこともできません。
資料の origin は、本体が出す短い期限の許可があるときだけ資料を開き、リクエストのたびに、見ている人がまだ見てよいかを確かめます。
詳しくは [reference](docs/reference.md#why-decks-are-on-a-separate-origin) にあります。

### リバースプロキシの後ろで

リバースプロキシの後ろでは、二つの origin に、一つの site の兄弟のサブドメインになる二つのホスト名を付けます。たとえば `PUBLIC_URL` に
`app.example.com`、`DECKS_URL` に `decks.example.com` を付け、`PUBLIC_URL` と `DECKS_URL` をそれにします。二つのホストは二つの origin なので、
資料の script はやはり本体を読めず、セッション cookie は host-only なので資料のホストには届きません。関係のない二つのドメインに分けず、一つの site に
置いてください。そうすれば本体のページの中で資料の frame は third party にならないので、third-party cookie を止めるブラウザ（既定の Safari と、
その設定にしたブラウザ）でも資料の origin の cookie が残ります（[How the decks origin serves a deck](docs/reference.md#how-the-decks-origin-serves-a-deck) を
見てください）。資料を別の site に置くと、frame の中の partitioned cookie を許すブラウザでしか動きません。資料の cookie は、二つの origin が一つの site にある場合でしか確かめていません。
プロキシはブラウザの `Host` ヘッダを変えずに渡します（nginx なら `proxy_set_header Host $host;`）。本体はそれを `Origin` と比べて、自分のページかどうかを見分けます。

nginx なら、二つの server block です（TLS は省きます）。`client_max_body_size` で 200 MB までの資料を通します：

```nginx
server {
  server_name app.example.com;
  client_max_body_size 200m;
  location / {
    proxy_pass http://127.0.0.1:3000;
    proxy_set_header Host $host;
  }
}
server {
  server_name decks.example.com;
  location / {
    proxy_pass http://127.0.0.1:3001;
    proxy_set_header Host $host;
  }
}
```

slidev-spot は `-e PUBLIC_URL=https://app.example.com -e DECKS_URL=https://decks.example.com` を付けて起動します。

## AI から使う

AI エージェントは、あなたと同じ入り口から slidev-spot を使います。置く、探す、消すのは CLI で、探し、読み、引用し、共有するのは MCP です。

置けるかどうかは、クライアントが何を動かせるかで決まります。サーバーに届くシェルのコマンドを動かせるクライアント（network を使ってよい設定にした、端末で動くコーディングエージェントなど）は、
下の CLI で置きます。MCP しか話せないクライアント（カスタムコネクタを足したチャットのアプリなど）は置けません。MCP の三つのツールは資料を探し、読み、
共有するもので、ファイルを受け取るツールはありません。そうしたクライアントから資料を使うときは、先に CLI で置き（自分で、またはシェルを使えるエージェントに頼んで）、
そのあと MCP のクライアントから探し、読み、引用し、共有します。

### CLI で置く

サーバーは自分の CLI を `/cli/slidev-spot.tgz` でログインなしに配るので、`npx` はサーバーに合う CLI を動かします。
個人の API トークン（**設定 → API トークン** か、`docker exec slidev-spot /slidev-spot token create --user <name> --name <label>` で作ります）を使い、
資料のフォルダで：

```sh
export SLIDEV_SPOT_URL=http://localhost:3000
export SLIDEV_SPOT_TOKEN=<token>
npx http://localhost:3000/cli/slidev-spot.tgz publish .
npx http://localhost:3000/cli/slidev-spot.tgz search 導入 --tag sales
npx http://localhost:3000/cli/slidev-spot.tgz delete <id> --yes
```

`publish` は資料をその資料の Slidev で build し（`slides.md` だけなら npm の `@slidev/cli` で）、`--prebuilt dist` なら build 済みのものを上げて、
資料の URL だけを標準出力に出します。`--json` なら何が起きても JSON のオブジェクトを一つだけ出し、終了コードは `0`、動かせないコマンドラインなら `2`、
それ以外は `1` です。だからエージェントは文章を読み解かずに結果で動けます。同じ名前でもう一度置くと版が増えます。

`delete` は、あなたの資料を一つ、すべての版、共有リンク、閲覧の記録ごと消します。元には戻せません。
`publish` と `search` が出す資料の URL（か、`--json` で出す id）を受け取り、資料を消せるのは持ち主だけです。
端末があり `--json` でもないときは、資料を示して、消す前に確かめます。`--yes`（`-y`）なら確かめずに消すので、エージェントやスクリプトはこちらを使います。
端末が無いか `--json` のときで、`--yes` も無いときは、何も送らずに断ります。個人の API トークンが要り、OAuth のアクセストークンは断られます。

CLI は npm に出していないので、ただの `npx slidev-spot` は動かさないでください。`npx` は registry でその名前のパッケージを何でも取ってきてしまいます。
どのオプションも、エラーのコードも、build の決まりも [reference](docs/reference.md#the-cli) にあります。

### MCP

`PUBLIC_URL/mcp`（ここでは `http://localhost:3000/mcp`）を、Claude などの MCP クライアントに remote（Streamable HTTP）のサーバーとして足します。ほかに
決めることはありません。クライアントは最初の `401` からどこでログインするかを知り、OAuth で自分を登録し、ブラウザで slidev-spot の
ログインと許可の画面を開きます。**許可する** と、クライアントはあなたとして動き、あなたが見られる資料だけを見て、三つのツールを使います：

| ツール | すること |
|---|---|
| `search_decks` | 言葉（`query`）と `tag` で、検索の欄と同じように資料を探します。 |
| `read_deck` | 資料の Markdown をページごとに読みます（`deck_id`、`from_page`、`to_page`）。どのページにも、引用するための URL が付きます。 |
| `set_visibility` | 自分の資料を誰が見られるかを変えます（`deck_id`、`level`、`groups`）。 |

**設定 → MCP クライアント** に、許可したクライアントがすべて並びます。**無効にする** と、そのトークンはすぐに使えなくなります。
本物の `read_deck` の呼び出しです。sandbox の中で、factory の playbook の MCP probe（小さな JSON-RPC のクライアント。`token.mjs` が、テストの ID プロバイダーのユーザー `u-aiko` として、同じ OAuth のログインでアクセストークンを取ります）を使い、そのユーザーが置いたサンプルの資料 sales-pitch で撮りました。資料の id はあなたのところでは変わります：

```sh
MCP_TOKEN="$(node .formica/playbooks/riita10069__slidev-spot/e2e/token.mjs http://localhost:3000 u-aiko)" \
  node .formica/playbooks/riita10069__slidev-spot/mcp/call.mjs http://localhost:3000 read_deck '{"deck_id":"aa5ec7fef0579f2f","from_page":1,"to_page":2}'
```

probe は JSON-RPC のリクエスト `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_deck","arguments":{"deck_id":"aa5ec7fef0579f2f","from_page":1,"to_page":2}}}`
をアクセストークンを付けて `/mcp` に送り、ツールの結果のテキストを出します。それがこの JSON です（資料は 4 ページで、`from_page` と `to_page` で最初の二ページを頼みました）：

```json
{"id":"aa5ec7fef0579f2f","title":"Lumen Analytics — 導入のご提案","url":"http://localhost:3000/decks/aa5ec7fef0579f2f","page_count":4,"pages":[{"page":1,"url":"http://localhost:3000/decks/aa5ec7fef0579f2f/1","markdown":"# Lumen Analytics\n\n導入のご提案 · Proposal\n\n<img src=\"/logo.svg\" class=\"w-24 mt-8\" alt=\"Lumen logo\">\n\n<!--\n最初に会社の紹介を三十秒で。Keep this under thirty seconds.\n-->"},{"page":2,"url":"http://localhost:3000/decks/aa5ec7fef0579f2f/2","markdown":"## 課題 · Problem\n\n- レポートが週に一度しか出ない\n- 数字の定義が部署ごとに違う\n- Reports arrive once a week\n\n::right::\n\n## 解決 · Solution\n\n- 毎朝 9 時に自動で配信\n- 指標の定義を一か所で管理\n- Metrics defined once"}]}
```

OAuth の endpoint、プロトコルの細部、API は [reference](docs/reference.md#oauth-for-ai-agents) にあります。

## 設定

設定はすべて環境変数で決めます。**読むもの** は、どのプログラムがその変数を読むかです。server（`slidev-spot` の binary と image。
`slidev-spot token create` も含みます）か、CLI（`slidev-spot publish`、`search`、`delete`）です。`HTTPS_PROXY` から下の行は、slidev-spot が使うライブラリが読むもので、
slidev-spot 自身のコードは読みません。それが要るネットワークやホストでだけ決めます。
`make test` は、この表をコードと突き合わせます（`test/e2e/tools/env-table.ts`）。コードが読むのにここに行の無い変数や、コードが読まない変数の行があると落ちます。

| 変数 | 読むもの | 用途 | 既定 | 必須 |
|---|---|---|---|---|
| `PORT` | server | 本体の origin（画面と API）のポート。 | `3000` | いいえ |
| `DECKS_PORT` | server | 資料の SPA を配る、資料の origin のポート。`PORT` と違うものにします。 | `3001` | いいえ |
| `DATA_DIR` | server | SQLite のデータベースと資料のファイルを置くディレクトリ。`DATABASE_URL` があればデータベースは置かず、`S3_*` の変数があれば書き込み中の上げたものだけ（`decks/.staging`）を置きます。 | image では `/data`、binary だけなら `./data` | いいえ |
| `DATABASE_URL` | server | `DATA_DIR` の SQLite のファイルの代わりにデータを置く PostgreSQL のデータベースの `postgres://` か `postgresql://` の URL。slidev-spot は起動のときに migration を当て、データベースに届かなければ一行を出して止まります。ログにはパスワードを隠し、query を外して出します。 | なし（`DATA_DIR` の SQLite） | いいえ |
| `S3_ENDPOINT` | server | 資料のファイルを置く S3 互換のサーバーの `scheme://host[:port]`。たとえば `https://s3.eu-west-1.amazonaws.com` や `http://minio:9000`（`http` は TLS なし）。path、query、user の部分は付けません。 | なし（資料のファイルは `DATA_DIR`） | ほかの `S3_*` と一緒に（四つすべてか、どれも無しか） |
| `S3_BUCKET` | server | 資料のファイルを置く bucket。先に作っておきます。slidev-spot は作りません。 | なし | ほかの `S3_*` と一緒に |
| `S3_ACCESS_KEY_ID` | server | その bucket のアクセスキー。ログには出しません。 | なし | ほかの `S3_*` と一緒に |
| `S3_SECRET_ACCESS_KEY` | server | その secret。ログには出しません。 | なし | ほかの `S3_*` と一緒に |
| `S3_REGION` | server | bucket の region。リクエストの署名に region が要るサーバーのためのものです。空なら、クライアントがサーバーに bucket の場所を尋ねます。 | なし（サーバーに尋ねる） | いいえ |
| `PUBLIC_URL` | server | ブラウザから届く、本体の origin の URL（`http` か `https` の絶対 URL）。 | `http://localhost:$PORT` | いいえ |
| `DECKS_URL` | server | ブラウザから届く、資料の origin の URL。`PUBLIC_URL` と別の origin にします。 | `http://localhost:$DECKS_PORT` | いいえ |
| `ADMIN_USERNAME` | server | 最初の管理者のユーザー名。`a-z`、`0-9`、`.`、`_`、`-` の 1〜64 文字（大文字は小文字にします）。管理者がいないあいだだけ使います。 | なし | 最初の起動で |
| `ADMIN_PASSWORD` | server | 最初の管理者の最初のパスワード。8〜72 バイト。管理者がいないあいだだけ使い、ログには出しません。 | なし | 最初の起動で |
| `OIDC_ISSUER` | server | OpenID Connect の ID プロバイダーの issuer の URL（`http` か `https` の絶対 URL。末尾の slash は落とします）。discovery document を `$OIDC_ISSUER/.well-known/openid-configuration` から読みます。 | なし（SSO は無効） | ほかの `OIDC_*` と一緒に（三つすべてか、どれも無しか） |
| `OIDC_CLIENT_ID` | server | ID プロバイダーでの slidev-spot の client ID。 | なし（SSO は無効） | ほかの `OIDC_*` と一緒に |
| `OIDC_CLIENT_SECRET` | server | その client の client secret。ログには出しません。 | なし（SSO は無効） | ほかの `OIDC_*` と一緒に |
| `SLIDEV_SPOT_URL` | CLI | 資料を置き、探し、消すサーバー。たとえば `http://localhost:3000`。`--url` があればそちらを使います。 | なし | `--url` を渡さないとき |
| `SLIDEV_SPOT_TOKEN` | CLI | API トークン（**設定 → API トークン**）。`--token` があればそちらを使います。`slidev build` の環境からは外し、CLI のメッセージでは伏せます。 | なし | `--token` を渡さないとき |
| `LC_ALL` | CLI | `LC_ALL`、`LC_MESSAGES`、`LANG` のうち空でない最初のものが、CLI のメッセージの言葉を決めます。`ja` で始まれば日本語、そうでなければ英語です。 | なし（システムの locale） | いいえ |
| `LC_MESSAGES` | CLI | `LC_ALL` を見てください。 | なし | いいえ |
| `LANG` | CLI | `LC_ALL` を見てください。 | なし | いいえ |
| `HTTPS_PROXY` | server と CLI | サーバーから OIDC の ID プロバイダーと S3 のサーバーへのリクエストのプロキシ（Go の `http.ProxyFromEnvironment`。小文字の形でも効きます）と、Node を `NODE_USE_ENV_PROXY=1` で動かしたときの CLI のリクエストのプロキシ。 | なし（直接） | いいえ |
| `HTTP_PROXY` | server と CLI | `http` の URL のための同じもの（CLI では、やはり `NODE_USE_ENV_PROXY=1` のときだけ）。 | なし（直接） | いいえ |
| `NO_PROXY` | server と CLI | プロキシを通さずに届くホスト（CLI では `NODE_USE_ENV_PROXY=1` のときだけ）。 | なし | いいえ |
| `SSL_CERT_FILE` | server | OIDC の ID プロバイダー、S3 のサーバー、PostgreSQL への TLS で、システムの代わりに信頼する CA 証明書の PEM ファイル。private CA などに使います。 | システムの CA 証明書 | いいえ |
| `SSL_CERT_DIR` | server | 同じ接続で、システムの代わりに信頼する CA 証明書のディレクトリ（`:` で区切ります）。 | システムの CA のディレクトリ | いいえ |
| `PG*` | server | `DATABASE_URL` があるとき、URL に書いていないところを libpq の変数（`PGHOST`、`PGPASSWORD`、`PGSSLMODE`、`PGSSLROOTCERT` など）で埋めます。 | なし | いいえ |
| `HOME` | server | `DATABASE_URL` があるとき、`~/.pgpass`、`~/.pg_service.conf`、`~/.postgresql` のクライアント証明書を探す場所。 | 利用者のホーム | いいえ |
| `SQLITE_TMPDIR` | server | SQLite の一時ファイルのディレクトリ（`DATABASE_URL` が無いとき）。 | `TMPDIR`、無ければ `/var/tmp`、`/usr/tmp`、`/tmp`、今のディレクトリのうち書き込める最初のもの | いいえ |
| `TMPDIR` | server と CLI | 一時ディレクトリ。`SQLITE_TMPDIR` が無いときの SQLite の一時ファイルと、CLI が上げる archive に使います。 | server：`/var/tmp`、`/usr/tmp`、`/tmp`、今のディレクトリのうち書き込める最初のもの。CLI：`TMP`、無ければ `TEMP`、それも無ければ `/tmp` | いいえ |
| `TMP` | CLI | `TMPDIR` が無いときの CLI の一時ディレクトリ。 | なし | いいえ |
| `TEMP` | CLI | `TMPDIR` も `TMP` も無いときの CLI の一時ディレクトリ。 | なし | いいえ |

## ライセンスとほかの文書

slidev-spot のライセンスは [Apache License 2.0](LICENSE) です。

- [docs/reference.md](docs/reference.md)：API、共有リンク、OAuth と MCP の詳しいこと、CLI のオプションと終了コード、検索、データの置き場所、
  PostgreSQL と S3、開発、end-to-end のテスト、依存するものとそのライセンス（英語）。
- [CONTRIBUTING.md](CONTRIBUTING.md#日本語)：CI が確かめること、それを手元で動かす方法、テストの決まり（English と日本語）。
- [docs/releases/v0.1.0.md](docs/releases/v0.1.0.md#日本語)：最初の版のリリースノート。
- [docs/releases/v0.2.0.md](docs/releases/v0.2.0.md#日本語)：0.2.0 のリリースノート。
- [docs/releases/v0.3.0.md](docs/releases/v0.3.0.md#日本語)：0.3.0 のリリースノート。
