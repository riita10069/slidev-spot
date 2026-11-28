# Constitution

1. 一つの Docker のコンテナで動き続ける。既定では外部の DB、検索エンジン、object storage、queue、cache のサービスを要る部品にしない。S3 互換と PostgreSQL は、選んだときだけ使う。
2. 資料の正本は、利用者が置いた SPA と slides.md のままにする。slidev-spot は資料を build も書き換えもしない。
3. 置かれた資料の SPA は、本体とは別の origin で配る。資料の JS から本体の cookie と API に触れられないようにする。
4. 画面、HTTP の API、MCP、CLI、資料の origin は、同じ見せる範囲の決まりを通る。どの入り口からも、見られない資料の題も本文も、あるかどうかも返さない。
5. 機能を足す前に、それが本当に要るかを Issue で確かめる。同じことが今ある機能でできるなら足さない。
6. どの変更も、単体テストと、製品を起動して人と AI と同じ入り口から確かめる playbook を通ったままにする。
7. サーバーは Go、CLI と画面は TypeScript で書く。画面は Vue と Vite で作り、Go のバイナリに埋め込む。依存は少なく保つ。
8. 画面の言葉は英語と日本語をそろえて出す。片方だけの文字列を足さない。
9. license は Apache-2.0。依存の license は Apache-2.0 と両立するものに限る。
