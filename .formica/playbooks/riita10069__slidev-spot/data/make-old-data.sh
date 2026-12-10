#!/bin/sh
# 出した版のデータを作る。人がリリースのあとに、sandbox の外の Linux で一度だけ走らせる。Go、Node、make、curl が要る。
#   sh make-old-data.sh <リポジトリ> <版の tag>
# tag を worktree に取り出して make deps と make build をし、rig と同じ環境変数 (OIDC は除く) で起こして、admin で sales-pitch を
# 二度上げる。止めたあとのデータディレクトリを tar と base64 にして、<版>-data.tgz.b64 を今のディレクトリに書く。rig の files に
# 足すのを忘れない。
set -eu
export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin
R=$(cd "${1:?usage: make-old-data.sh <repo> <tag>}" && pwd); G=$(mktemp -d); PB=$R/.formica/playbooks/riita10069__slidev-spot
V=${2:?usage: make-old-data.sh <repo> <tag>}
W=$G/$V
git -C "$R" worktree remove --force "$W" 2>/dev/null || true
git -C "$R" worktree add -f -q "$W" "$V"
cd "$W"
[ -x bin/slidev-spot ] || make deps > "$G/$V-deps.log" 2>&1 || { tail -20 "$G/$V-deps.log"; exit 1; }
[ -x bin/slidev-spot ] || make build > "$G/$V-build.log" 2>&1 || { tail -20 "$G/$V-build.log"; exit 1; }
D=$G/$V-data
rm -rf "$D" && mkdir -p "$D"
rm -rf "$G/decks" && sh "$PB/data/unpack-decks.sh" "$G/decks" >/dev/null
export PORT=3000 DECKS_PORT=3001 PUBLIC_URL=http://127.0.0.1:3000 DECKS_URL=http://127.0.0.1:3001 DATA_DIR=$D ADMIN_USERNAME=admin ADMIN_PASSWORD=formica-playbook-admin
./bin/slidev-spot > "$G/$V-server.log" 2>&1 &
pid=$!
for i in $(seq 60); do curl -sf -m 2 http://127.0.0.1:3000/healthz >/dev/null && break; sleep 1; done
curl -sf -m 2 http://127.0.0.1:3000/healthz >/dev/null || { tail -20 "$G/$V-server.log"; kill $pid; exit 1; }
DECKS=$G/decks node "$PB/e2e/publish.mjs" http://127.0.0.1:3000 admin sales-pitch | cut -c1-200
DECKS=$G/decks node "$PB/e2e/publish.mjs" http://127.0.0.1:3000 admin sales-pitch | cut -c1-200
node "$PB/e2e/as.mjs" http://127.0.0.1:3000 admin GET /api/decks | cut -c1-400
kill $pid; wait $pid 2>/dev/null || true
tar -czf - -C "$D" . | base64 -w0 > "$OLDPWD/$V-data.tgz.b64"
git -C "$R" worktree remove --force "$W"; echo "wrote $V-data.tgz.b64"
