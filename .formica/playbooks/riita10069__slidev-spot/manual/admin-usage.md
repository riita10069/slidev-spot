# 管理者が週ごとの使われ方を見て、AI からの操作の割合を読む

vision の KPI の三つ、新しく置かれた資料の数、開かれた資料の数、AI の client から CLI と MCP で行われた操作の割合が、管理者の画面の使われ方のタブで、歩いた操作と同じ数で出ることを確かめる。数えるのは操作の数だけで、誰がどの資料に何をしたかは残さない。

入口の数え分けは、名乗り方で決まる。画面の cookie は画面、個人の API token (ssp_ で始まる) は CLI、MCP の OAuth の token は MCP。cli の probe は試験の都合で OAuth の token を使うので MCP に数えられる。CLI として数えさせるときは cli-personal の probe を使う。publish と as の probe は画面の cookie で名乗るので画面に数える。

1. 空の DATA_DIR で起動し、admin として管理者の画面を開き、使われ方のタブを選ぶ。どの週にも操作が無いことを、空の表ではなく、まだ数えるものが無いという言葉で伝えることを見る。
2. 次を順に行う。`publish admin sales-pitch` で画面として一つ置く。`cli-personal publish "$DECKS/team-theme" --prebuilt "$DECKS/team-theme/dist"` で CLI として一つ置く。`mcp-as u-aiko search_decks '{"query":"design"}'` で MCP として一度探す。sales-pitch を Aiko の画面で一度開く。
3. 使われ方のタブを開き直す。今の週の行に、新しく置かれた資料が 2、開かれた資料が 1 以上、AI の client からの割合が 0 より大きく 100% より小さく出ることを見る。今の週を開き、種類ごとの内訳で、新しく置いたのが画面に 1 と CLI に 1、探したのが MCP に 1 あることを見る。数が歩いた操作と合わなければ落ちとする。
4. `as admin GET /api/admin/kpis` の答えの今の週が、画面と同じ数であることを見る。答えにも画面にも、利用者の名前、資料の題、検索の言葉が出ないことを見る。使われ方を読むことそのものが数に足されないことを、二度続けて読んで同じ数であることで見る。
5. `as u-ben GET /api/admin/kpis` が断られることを見る。Ben として画面を開き、管理者の画面にも使われ方にも着けないことを見る。
6. 日本語 (locale ja-JP) で開き、週の始まりの日付と割合が日本語の書き方で出て、表が枠からはみ出さないことをスクショで見る。
