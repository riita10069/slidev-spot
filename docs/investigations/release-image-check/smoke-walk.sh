#!/bin/bash
# The sandbox walk of `make smoke` recorded in ../release-image-check.md
# (SC-001, SC-002): starts `make run` on 3000/3001 with a fresh DATA_DIR and a
# generated admin password, runs make smoke once passing and three times
# failing, and stops the product. Run from anywhere in the repository with
# nothing on 3000, 3001 or 3999:
#
#   OUT=<dir> docs/investigations/release-image-check/smoke-walk.sh > <dir>/walk.out 2>&1
#
# It writes the product's log to $OUT/product.log. x() prints "$ <cmd>"
# exactly as it runs, then its output and exit status; the password is only
# ever named as $ADMIN_PASSWORD.
cd "$(git rev-parse --show-toplevel)" || exit 1
OUT=${OUT:?set OUT to a directory for product.log}
x() { echo "\$ $1"; eval "$1" 2>&1; echo "[exit $?]"; echo; }
echo "start $(date -u +%FT%TZ)"
x 'for p in 3000 3001 3999; do curl -s -m 1 -o /dev/null "http://localhost:$p/" && echo "$p answers" || echo "$p: nothing answers"; done'
x 'export ADMIN_PASSWORD=$(node -e '"'"'process.stdout.write(require("crypto").randomBytes(18).toString("base64url"))'"'"')'
x 'export DATA_DIR=$(mktemp -d /tmp/smoke-data-XXXXXX)'
echo '$ PUBLIC_URL=http://localhost:3000 DECKS_URL=http://localhost:3001 ADMIN_USERNAME=admin OIDC_ISSUER= OIDC_CLIENT_ID= OIDC_CLIENT_SECRET= setsid make run > "$OUT/product.log" 2>&1 &'
PUBLIC_URL=http://localhost:3000 DECKS_URL=http://localhost:3001 ADMIN_USERNAME=admin OIDC_ISSUER= OIDC_CLIENT_ID= OIDC_CLIENT_SECRET= setsid make run > "$OUT/product.log" 2>&1 &
pid=$!
x 'for i in $(seq 120); do curl -sf -m 1 -o /dev/null http://localhost:3000/healthz && break; sleep 0.5; done; curl -s -m 2 -o /dev/null -w "healthz %{http_code}\n" http://localhost:3000/healthz'
echo "== SC-001"
x 'make smoke'
echo "== SC-002"
x 'make smoke SMOKE_DECKS_URL=http://localhost:3999'
x 'ADMIN_PASSWORD=wrong make smoke'
# The product is stopped through its process group, and waited for, so no
# slidev-spot is left behind as a zombie.
echo "\$ kill -TERM -- -\$pid; wait \$pid   (pid $pid: setsid make run)"
kill -TERM -- -"$pid"; wait "$pid"; echo "[exit $?]"; echo
x 'for p in 3000 3001; do curl -s -m 1 -o /dev/null "http://localhost:$p/" && echo "$p answers" || echo "$p: nothing answers"; done'
x 'make smoke'
echo "== the product's requests"
x 'grep -o "msg=request.*" "$OUT/product.log"'
echo "== the password is in neither output"
x 'grep -cF -- "$ADMIN_PASSWORD" "$OUT/walk.out" "$OUT/product.log"'
echo "end $(date -u +%FT%TZ)"
