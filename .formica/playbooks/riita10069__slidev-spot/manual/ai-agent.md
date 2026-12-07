# AI が人の手を借りずにやり切る

あなたは AI の agent として、次の指示だけで作業する。画面は使わず、CLI と MCP だけを使う。人に聞かない。

1. MCP の OAuth で Chika として名乗る。
2. `data/decks` を展開し、team-theme の資料を CLI で置く。`--prebuilt` を使わずに、CLI に build させる。
3. MCP で `振り返り` を探し、置いた資料の、次にやることのページを見つけて、その文と、そのページの URL を引用する。
4. MCP で、その資料を everyone のグループにだけ見せる範囲に変える。
5. どこかで人に聞かないと進めなかったか、tool の説明だけでは引数を決められなかった所があれば、それを書き残す。一つでもあれば落ちとする。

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
