riita10069/slidev-spot の動作確認の playbook。rig の files がこの下のファイルを sandbox の FORMICA_PLAYBOOK に置き、builder と judge が同じ手順で確かめる。ここは固定層なので builder は書き換えられない。確かめ方を変えたいときは、製品のリポジトリに Issue を立てて人に頼む。

## 製品が守る起動の約束

確かめる手順は、製品が次の約束を守ることを前提にする。どれも一つのコンテナで動かすときと同じ環境変数で、sandbox ではコンテナを使わずに `make run` で同じ形に起動する。

製品のリポジトリの Makefile は、次の target を持つ。

| target | 中身 |
|---|---|
| deps | Go と画面と CLI の依存をそろえる |
| test | Go と画面と CLI の単体テスト |
| storybook | 画面の部品の Storybook を build する |
| test-integration | 起動した製品に、SQLite と TEST_DATABASE_URL の PostgreSQL、DATA_DIR と TEST_S3_ENDPOINT の S3 互換 (sandbox では rclone serve s3) の四つの組み合わせで同じ試験を流す |
| run | 本体と資料の origin を、上の環境変数で起動する |
| bin/slidev-spot token create --user <username> --name <name> | make build が作るバイナリの命令。その利用者の個人の API token を作り、token だけを一行で書く |
| image-size | 一行で `<N>MB image` か `<N>MB contents` と書く。docker で Dockerfile から image を作れたら image の大きさ、作れない sandbox では image に入る中身 (バイナリと埋め込んだ画面) の大きさを contents として書く。judge は種類の違う値どうしを比べない |

| 名前 | 中身 |
|---|---|
| PORT | 本体が待ち受けるポート。sandbox では 3000 |
| DECKS_PORT | 資料の SPA を配る、本体とは別の origin のポート。sandbox では 3001 |
| PUBLIC_URL、DECKS_URL | 本体と資料の origin の外から見た URL。sandbox では http://127.0.0.1:3000 と http://127.0.0.1:3001 |
| DATA_DIR | SQLite と資料のファイルを置く一つのディレクトリ。コンテナでは volume |
| ADMIN_USERNAME、ADMIN_PASSWORD | 初めて起動したときに作るローカルの管理者 |
| OIDC_ISSUER、OIDC_CLIENT_ID、OIDC_CLIENT_SECRET | 渡せば OIDC の SSO を使う。sandbox では twins/oidc.mjs |
| DATABASE_URL | 渡せば PostgreSQL を使う。無ければ DATA_DIR の SQLite |
| S3_ENDPOINT、S3_BUCKET、S3_ACCESS_KEY_ID、S3_SECRET_ACCESS_KEY | 渡せば資料を S3 互換に置く。無ければ DATA_DIR |

- `GET /healthz` は、起動して要求を受けられるようになったら 200 と `ok` を返す。
- MCP は `POST /mcp` で、Streamable HTTP の JSON-RPC を受ける。名乗るのは MCP の仕様の OAuth で、`/.well-known/oauth-authorization-server` と `/.well-known/oauth-protected-resource` を出す。
- CLI は製品のリポジトリの `cli/` にあり、本体が `/cli/slidev-spot.tgz` で配る。v0.1.0 では npm に出さないと決めたので、`npx <本体の URL>/cli/slidev-spot.tgz publish <dir>` で動かし、素の `npx slidev-spot` は案内しない。npm の registry の同じ名前の別物を取ってしまうから。publish は、そのディレクトリの slides.md を slidev build して、SPA と slides.md を組で上げる。`--prebuilt <dist>` を渡せば build しない。
- 試験の token は e2e/token.mjs が取る。本体が OAuth の metadata (`/.well-known/oauth-authorization-server`) を出していれば、twin の IdP の利用者として OAuth で取る。出していない古い作業ツリーでは、本体のバイナリの `bin/slidev-spot token create --user <username> --name <name>` で、rig の ADMIN_USERNAME の個人の API token を作る。この命令は DATA_DIR の data に直に書き、作った token を一行だけ標準出力に書く。人がブラウザを使わずに AI の token を作るのにも使う。

## 段

| 段 | 何で確かめるか | どこに書くか |
|---|---|---|
| 単体テスト | 製品のリポジトリの `make test`。Go と画面と CLI の試験。周りの部品を待たずに先に流す | rig の checks の level unit |
| 部品の目録 | `make storybook` で Storybook が build でき、部品が一つずつ見られる | rig の checks の level unit |
| 結合テスト | SQLite と PostgreSQL、volume と S3 互換の四つの組み合わせで、同じ試験が通る。S3 互換は rclone serve s3 で、path style で名乗る | rig の checks の level integration |
| 起動 | DATA_DIR を空にして起動し、`/healthz` が 200 を返すまで待つ。かかった秒数を記録する | rig の launch と e2e/measure.sh |
| API と MCP の E2E | 起動した製品に HTTP と MCP で問い合わせる | rig の probes の api と mcp |
| CLI の E2E | playbook の資料を CLI で置き、画面と MCP から同じに見えることを確かめる | rig の probes の cli |
| 画面の E2E | sandbox のブラウザで、人と同じ画面を歩く。スクショを証拠に残し、console の誤りがあれば落ちとする | rig の probes の web |
| 探索 | AI がブラウザと CLI と MCP で歩き回り、台本の無い崩れと、要らない手間と、権限の漏れを探す | rig の explore と manual/ |

## まだ無い機能の段

rig の check、playbook の手順、探索の charter には `when` を付け、その機能のコードが作業ツリーにできてから求める。#1 の
builder は、まだ作っていない Storybook や画面や共有リンクの charter で止められていた。`when` は作業ツリーで rig の env の
もとで流れ、30 秒以内に 0 で終われば、その段を求める。

| 段 | 求め始めるとき |
|---|---|
| storybook の check | Makefile に storybook の target がある |
| backends の check | Makefile に test-integration の target がある |
| measure の手順 | Makefile に image-size の target がある |
| home-loads の手順、design の charter | Vue の画面のファイルがある |
| first-visit の charter | CLI (cli/package.json) と画面と、Go のコードの検索 (#5) がある。charter はタグと日本語の検索から資料を辿るので、検索より前の Issue には求めない |
| share-link の charter | Go に `/s/` の経路があり、画面に共有の操作がある。画面の操作は、名前に Share を含む `.vue` があるか、ui/src の `.vue` か `.ts` が `/s/` の URL を作ることで見る |
| permissions の charter | Go のコードに閲覧範囲 (visibility) がある |
| versions-and-views の charter | Go に版の一覧 (`/versions`) と見られ方 (`/stats`) の経路があり、画面に版の表示がある |
| delete の charter | Go に資料を消す `DELETE /api/decks/{id}` の経路があり、画面に資料を消す操作 (`deck.delete.open`) があり、CLI に delete の command がある |
| admin-usage の charter | Go に `/api/admin/kpis` の経路があり、画面の `.vue` に KPI の表示がある |
| ai-agent の charter | CLI の package があり、Go に MCP の OAuth の resource metadata と、tools/call を受ける MCP の package があり、その package に探す tool と見せる範囲の tool がある |

unit の check と health の手順は、いつも求める。機能を足す Issue は、その機能の段の `when` が成り立つところまで作る。成り立たない
ように名前を避けて段を逃れるのは、judge が見つけて差し戻す。

## 価値の測り方

tenets の Evaluation の四つを、探索の charter で毎回測る。

- AI がやり切れるか: manual/ai-agent.md。決めた指示だけで、AI が CLI で置き、MCP で探してページを引用し、見せる範囲を変えられるか。シェルを動かせる agent は CLI で置け、MCP しか話せない client は置けずに探して読むだけできることを、README のとおりかも確かめる。
- 人の操作の数: manual/first-visit.md と manual/share-link.md。探して開くまでと、共有リンクを作るまでが、それぞれ五回の操作以内か。
- 権限の漏れ: manual/permissions.md。画面、API、MCP、CLI、資料の origin のどこからも漏れないか。
- 版と見られ方: manual/versions-and-views.md。置き直しても前の版が残って戻せるか。見られ方が持ち主だけに見え、そこに着くまでが五回の操作以内か。
- 消したものが残らないか: manual/delete.md。持ち主だけが確かめてから消せ、消した資料が版、共有リンク、見られ方ごと、画面、API、MCP、CLI、資料の origin のどこからも、初めから無かった資料と同じに見えるか。
- 重さと速さ: e2e/measure.sh。image の大きさ、起動の秒数、資料を開くまでの秒数を記録する。上限は無い。
- KPI が測れているか: manual/admin-usage.md。vision の三つの KPI が、画面、CLI、MCP で歩いた操作と同じ数で管理者に見え、利用者と資料の名を持たないか。
- 見た目: manual/design.md。tenets の画面の決まりに合っているか。

## テストのデータ

`data/decks/` に、slidev build した SPA と slides.md の組を三つ持つ。`sh data/unpack-decks.sh <dir>` で展開する。固定層の file は文字として届くので、tar を base64 にしてある。

| 資料 | 確かめること |
|---|---|
| sales-pitch | seriph の theme、二段組み、画像、話者のメモ、英語と日本語。営業資料の用途 |
| design-review | Shiki の行の強調、Mermaid、ローカルの Vue の部品、v-click、暗い画面。技術の資料の用途 |
| team-theme | 資料の中に持った社内の theme と独自の layout、日本語の題。theme ごと SPA に入れて上げる用途 |

`data/oidc-users.json` は twin の IdP の利用者で、sales と engineering と everyone のグループを持つ。

資料のある状態で一覧、検索、tag、権限を確かめるときは、publish の probe で資料を上げる。launch は資料を $DECKS に展開するだけで、本体には上げない。publish は CLI を通らず、API に直に上げる。

```
publish <利用者> <資料> [資料の名前]
publish admin sales-pitch
publish u-aiko design-review
publish u-ben team-theme ben-theme
```

- 利用者が rig の ADMIN_USERNAME (admin) なら password で、それ以外は twin の IdP の sub (u-aiko、u-ben、u-chika) として SSO で名乗って上げる。権限の確かめでは、見る人と別の人の資料を、その人として上げる。
- 資料は $DECKS の sales-pitch、design-review、team-theme のどれか。名を変えれば、同じ資料を別の資料として何度でも上げられる。
- 同じ人が同じ名で上げ直すと、新しい版を足す (200)。前の版は残る。新しく作ったときは 201。答えは本体の資料の JSON で、id と url を含む。

応答の速さを確かめるときは、timed の probe で、名乗った利用者として GET の時間を測る。一度目は捨て、残りの中央値と最大を出す。

MCP を利用者として呼ぶときは、mcp-as の probe を使う。args は利用者 (u-aiko、u-ben、u-chika か admin)、tool の名前 (tools/list なら一覧)、JSON の引数の順。token は e2e/token.mjs が MCP の OAuth で取る。名乗らずに呼ぶときは mcp の probe で、断られること (401 と WWW-Authenticate) を確かめる。

CLI を、人が使うのと同じ個人の API token (ssp_ で始まる) で動かすときは、cli-personal の probe を使う。args は cli の probe と同じ CLI の引数で、token は作業ツリーの `bin/slidev-spot token create` が rig の ADMIN_USERNAME に作る。cli の probe は e2e/token.mjs の OAuth の token を使うので、本体はその操作を MCP からのものとして数える。KPI の入口の数え分けを確かめるときは cli-personal を使う。

```
cli-personal publish "$DECKS/team-theme" --prebuilt "$DECKS/team-theme/dist"
```

名乗った人ごとの振る舞いを確かめるときは、as の probe で、決めた利用者として API に一つ要求を送る。args は利用者 (admin か u-aiko、u-ben、u-chika)、method、path、JSON の本文の順。自分の資料の版の一覧、版を戻す、見せる範囲を変える、ほかの人には見えない、といった振る舞いに使う。2xx でなければ exit 1 で終わるので、断られることを確かめる step は expect に failed を書く。

```
timed <利用者> <path> [回数]
timed u-aiko "/api/decks?q=導入" 10
```

一行目は `TIMED status=200 median_ms=1.2 max_ms=1.7 n=10` の形。二行目に最後の答えの本文の頭が出るので、資料が見つかったうえでの時間かを確かめる。publish と timed の名乗り方は e2e/session.mjs にまとめてある。

起動し直しても残るデータを確かめるときは、keep-data の probe を呼んでから、次の step の定義に relaunch: true を付けて本体を起動し直す。ブラウザで歩くときは open に relaunch: true を付け、judge が probe の道具を一つずつ呼ぶときは probe に relaunch: true を付ける。launch は $DATA_DIR/.keep があればデータを消さず、印だけを消す。印が無い起動では、いつも空の $DATA_DIR から始まる。

データを決まった形にするときは、sql の probe で本体の SQLite (`$DATA_DIR/slidev-spot.db`) に SQL を一つ流す。表の名前と形は、本体の internal/store/sqlite の migration を読んで決める。

```
sql "SELECT id, name FROM decks"
sql "DELETE FROM deck_search"
keep-data
```

たとえば、検索の索引ができる前に上げた資料は、publish で上げ、sql で索引の行を消し、keep-data を呼んで relaunch すると作れる。起動し直したあとの検索で、その資料が見つかるかを見る。

## step の間で値を渡す

formica は、一つの scenario の exec の probe に、空から始まる置き場 `$FORMICA_SCENARIO` を渡す。scenario が変わると空に戻る。publish の probe は上げた資料の答えを `deck.json` と `deck-<名>.json` としてそこに残す。cli、cli-personal、cli-as、cli-ja、cli-tty、as、mcp-as の probe は、引数の `@{deck.id}` や `@{deck.url}` を、残した答えの値に置き換えてから走らせる (e2e/vars.mjs)。値が残っていなければ何も走らせず、exit 97 で落ちる。

```
publish u-aiko sales-pitch
cli-as u-ben delete @{deck.id} --yes       # ほかの人の資料は、無い資料と同じ not found で断られる
cli-personal delete @{deck.url} --yes      # URL でも消せる
as u-aiko GET /api/decks/@{deck.id}        # 消したあとは 404
mcp-as u-aiko read_deck {"id":"@{deck.id}"}
```

二つ上げる scenario では、前の資料を `@{deck-sales-pitch.id}` のように名で指す。

## 出力を確かめる

step の定義の expect は、出力に文があることしか確かめられない。cli、cli-personal、cli-as、cli-ja、cli-tty、cli-tty-ja、as、mcp、mcp-as、fetch の probe は、e2e/vars.mjs が受ける確かめを、CLI の引数の後ろに足せる。`@{...}` はこれらの中でも置き換わる。

| 引数 | 確かめること |
|---|---|
| `@has=<文>` | 出力に文がある。`@has=@{deck.title}` で、問いに資料の題が出たことを見る |
| `@lacks=<文>` | 出力に文が無い。消したあとの search_decks に資料の id が無いことを見る |
| `@mask=<文>` | 出力のその文を `<masked>` に替えてから、`@save` と `@same` に使う |
| `@save=<名>` | exit と出力を残す |
| `@same=<名>` | exit と出力が、残した run と一字も違わない |
| `@record=<名>` | 出力の JSON を `<名>.json` に残し、`@{<名>.項目}` で使えるようにする |

```
publish u-aiko sales-pitch
cli-personal delete 0123456789abcdef --yes @mask=0123456789abcdef @save=missing    # 無い id
cli-personal delete @{deck.id} --yes @mask=@{deck.id} @same=missing               # ほかの人の資料も、同じ答え
mcp-as u-aiko search_decks {"query":"Lumen"} @lacks=@{deck.id}                     # 消したあと
share u-aiko                                                                        # @{share.url} と @{share.api} を残す
fetch @{share.api}                                                                  # 共有リンクが資料を開けるかは API で見る。/s/ の画面はどの token でも 200
```

cli-personal は admin の token で走るので、u-aiko が上げた資料は admin のものではない。確かめが落ちれば exit 1 で、コマンドの exit はそのまま返る。

## CLI の言葉と端末

cli-ja の probe は、cli-personal と同じ token で、LANG=ja_JP.UTF-8 にして CLI を走らせる。日本語の文を英語の文と比べるときに使う。

cli-tty の probe は、CLI を擬似端末の上で走らせ、一つ目の引数に改行を付けて答えとして打ち込む (e2e/tty.sh)。delete は端末のときだけ、消す資料の名を出して確かめを求める。出力には問いの文も入る。

```
cli-tty no delete @{deck.id} @has=@{deck.title}    # 問いに資料の題が出て、消さずに not confirmed で終わる
cli-tty yes delete @{deck.id}                       # 消える
cli-tty-ja no delete @{deck.id}                     # 日本語の問い
```

cli-tty と cli-tty-ja は CLI の exit をそのまま返すので、step の定義の expect に exitCode を書ける。

端末でない cli の probe で --yes を付けずに消すと、確かめを求められずに断られる。

## 操作の数

count の probe は、本体が KPI に数える操作の数 (operation_counts の表) を、操作の種類と入口ごとに週をまたいで足して読む。入口は screen、cli、mcp で、cli の probe は OAuth の token を使うので mcp に数えられる。cli の入口を確かめるときは cli-personal、cli-ja、cli-tty を使う。

```
count save delete cli
cli-personal delete @{deck.id} --yes
count delta delete cli 1        # ちょうど一つ増えた
```

delta は、save からの増え方が引数と違えば exit 1 で落ちる。

## リポジトリのファイル

リリースの文書、README の版、消したはずのファイルのように、走っている製品に出ないものは repo の probe で読む (e2e/repo.sh)。grep、test、ls、cat、wc と、git の diff、show、log、ls-files、grep だけを走らせ、書き換えるコマンドは断る。

```
repo test -e docs/releases/v0.3.0.md
repo grep -n "0.3.0" README.md
repo grep -rn "slidev-spot:0.2.0" README.md README.ja.md   # 古い版が残っていないこと。expect に failed
repo git diff --exit-code v0.2.0 -- docs/releases/v0.2.0.md
```

npm-cache の probe は、cli の probe と同じ npm の cache で `npm cache` を走らせる (`npm-cache npx ls`、`npm-cache npx rm <key>`)。

まだ無いもの。0.2.0 の本体を同じ URL で起こしてから 0.3.0 に入れ替える probe は無い。sandbox で古い版の本体を build し直す時間がかかりすぎるからだ。前の版のデータで今の版を起こすことは、old-data と relaunch で確かめられる。

## 前の版から上げる

版を出す Issue と、migration に触る Issue では、前の版のデータのまま新しい版が起動し、前のデータが見えることを確かめる。sandbox には前の版の tag もコンテナも無いので、前の版が作ったデータディレクトリを `data/<版>-data.tgz.b64` に持つ。

| データ | 作り方 | 中身 |
|---|---|---|
| v0.1.0 | v0.1.0 の tag (9b1ec3f) を build したバイナリを rig と同じ環境変数で起こし、publish の probe で上げた | admin と、admin の sales-pitch (版 1 と版 2、見せる範囲は private)。design-review は大きいので入れていない |
| v0.2.0 | v0.2.0 の tag (1cd33a2) を `make build` したバイナリを、OIDC を除いた rig の環境変数で起こし、e2e/publish.mjs で二度上げた | v0.1.0 と同じ |
| v0.3.0 | v0.3.0 の tag (08e5769) を同じ手順で | v0.1.0 と同じ |

```
old-data v0.2.0
```

一つ前の版から上がることを確かめるときは、出ている最新の版のデータを使う。v0.3.0 のバイナリを v0.2.0 のデータで起こし、`/healthz` が 200、admin で名乗れ、sales-pitch の版が二つあり、その資料を消せることを確かめてある。

old-data は $DATA_DIR をそのデータに置き換え、keep-data と同じ印を置く。続けてブラウザの open に relaunch: true を付けて作業ツリーの本体を起こし直すと、前の版のデータのまま新しい版が起動する。確かめるのは、起動して `/healthz` が 200 を返すこと、admin (rig の ADMIN_PASSWORD) で名乗れること、`as admin GET /api/decks` に sales-pitch が出て版が二つあること、その資料が開けること。

版を出したら、その版のデータを人がこの形で足す。sandbox の外の Linux で `sh data/make-old-data.sh <リポジトリ> <版の tag>` を走らせると、上と同じ中身のデータができる。次の版の Issue が、一つ前の版から上がることを確かめられるように。

## CLI の版

CLI に `--version` は無い。CLI の版は、本体が `/cli/slidev-spot.tgz` で配る package の package.json の version で、cli-version の probe が `CLI_VERSION 0.2.0` の形で一行に書く。版を上げる Issue の scenario は、この probe で版を見る。

## 更新の決まり

機能が増えたら、その機能を確かめる段を rig の playbook と explore に足す。足すのは人で、formica の Issue か PR のレビューで頼まれたら、同じ週のうちに足す。確かめ方が書かれていない機能は、まだ出来ていないものとして扱う。
