#!/bin/bash
# The checks and measurements on the head recorded in ../release-image-check.md
# ("The checks on the head"). Run from anywhere in the repository:
#
#   OUT=<dir> docs/investigations/release-image-check/head-run.sh checks > <dir>/checks.out 2>&1
#   OUT=<dir> docs/investigations/release-image-check/head-run.sh walk > <dir>/walk.out 2>&1
#
# checks: go clean -testcache, make test, make storybook, make test-integration
# (with the TEST_* variables of the caller's environment), make image-size.
# Each target's whole output goes to $OUT/<target>.log; this script prints the
# command, its start and end (UTC), its exit status and the log's last lines.
#
# walk: with nothing on 3000 and 3001, builds, then starts `make run` with the
# README's environment (PUBLIC_URL http://localhost:3000, DECKS_URL
# http://localhost:3001, ADMIN_USERNAME=admin, a fresh DATA_DIR, empty OIDC_*)
# and a password generated here, only ever named as $ADMIN_PASSWORD. It times
# startup from make's `exec ./bin/slidev-spot` line (the build is over) to the
# first 200 from /healthz, runs `make smoke` with a time stamp on each line
# (the deck-origin GET, with the check of its body, is the time between the
# `read the deck` and the `deck origin` lines), runs `make smoke` again (SC-001), stops the product
# and counts the password in the outputs. The product's log is $OUT/product.log.
cd "$(git rev-parse --show-toplevel)" || exit 1
OUT=${OUT:?set OUT to a directory for the logs}
now() { date +%s.%N; }
sub() { awk -v a="$1" -v b="$2" 'BEGIN { printf "%.3f", a - b }'; }
x() { echo "\$ $1"; eval "$1" 2>&1; echo "[exit $?]"; echo; }

checks() {
  echo "head $(git rev-parse --short HEAD), working tree: $(git status --short | wc -l) changed files"
  for t in 'go clean -testcache' 'make test' 'make storybook' 'make test-integration' 'make image-size'; do
    log="$OUT/$(echo "$t" | tr ' ' '-').log"
    echo "\$ $t > $log"
    echo "start $(date -u +%T)"
    eval "$t" > "$log" 2>&1
    s=$?
    echo "end $(date -u +%T)"
    echo "[exit $s]"
    tail -n 3 "$log" | sed 's/^/  | /'
    echo
  done
  x 'command -v docker || echo "docker: not on PATH"'
  x 'wc -c < bin/slidev-spot'
}

walk() {
  echo "start $(date -u +%FT%TZ), head $(git rev-parse --short HEAD)"
  x 'for p in 3000 3001; do curl -s -m 1 -o /dev/null "http://localhost:$p/" && echo "$p answers" || echo "$p: nothing answers"; done'
  # Another server on these ports would answer /healthz and the smoke check
  # in the product's place, so the walk stops.
  for p in 3000 3001; do
    if curl -s -m 1 -o /dev/null "http://localhost:$p/"; then echo "walk: $p is taken; stop"; exit 1; fi
  done
  x 'make build > "$OUT/build.log" 2>&1'
  x 'export ADMIN_PASSWORD=$(node -e '"'"'process.stdout.write(require("crypto").randomBytes(18).toString("base64url"))'"'"')'
  x 'export DATA_DIR=$(mktemp -d /tmp/smoke-data-XXXXXX)'
  echo '$ PUBLIC_URL=http://localhost:3000 DECKS_URL=http://localhost:3001 ADMIN_USERNAME=admin OIDC_ISSUER= OIDC_CLIENT_ID= OIDC_CLIENT_SECRET= setsid make run > "$OUT/product.log" 2>&1 &'
  t0=$(now)
  PUBLIC_URL=http://localhost:3000 DECKS_URL=http://localhost:3001 ADMIN_USERNAME=admin OIDC_ISSUER= OIDC_CLIENT_ID= OIDC_CLIENT_SECRET= setsid make run > "$OUT/product.log" 2>&1 &
  pid=$!
  texec='' thealth=''
  for i in $(seq 3000); do
    [ -z "$texec" ] && grep -q '^exec \./bin/slidev-spot' "$OUT/product.log" && texec=$(now)
    if [ -n "$texec" ] && [ "$(curl -s -m 1 -o /dev/null -w '%{http_code}' http://localhost:3000/healthz)" = 200 ]; then thealth=$(now); break; fi
    sleep 0.02
  done
  # The product started here wrote its ready line and still runs; else the
  # 200 came from elsewhere, or never came.
  if [ -z "$thealth" ] || ! grep -q 'msg=ready port=3000 decks_port=3001 public_url=http://localhost:3000 decks_url=http://localhost:3001 ' "$OUT/product.log" || ! kill -0 "$pid" 2>/dev/null; then
    echo "walk: the product did not start; stop"; kill -TERM -- -"$pid" 2>/dev/null; wait "$pid"; exit 1
  fi
  echo "make run started; its build took $(sub "$texec" "$t0") s"
  echo "startup (exec ./bin/slidev-spot -> first /healthz 200): $(sub "$thealth" "$texec") s"
  x 'grep -o "msg=.*startup_ms=[0-9]*" "$OUT/product.log"'
  echo "== the smoke check, each line with its time (s since the command started)"
  echo '$ make smoke'
  # Each line is stamped with bash's $EPOCHREALTIME as it is read (no
  # process is started per line), and awk prints the seconds since the start.
  ts=$EPOCHREALTIME
  make smoke 2>&1 | while IFS= read -r l; do printf '%s %s\n' "$EPOCHREALTIME" "$l"; done |
    awk -v t="$ts" '{ d = sprintf("%.4f", $1 - t); sub(/^[^ ]+/, d); print }'
  echo "[exit ${PIPESTATUS[0]}]"
  echo "make smoke took $(sub "$EPOCHREALTIME" "$ts") s"
  echo
  echo "== SC-001 again"
  x 'make smoke'
  echo "\$ kill -TERM -- -\$pid; wait \$pid   (pid $pid: setsid make run)"
  kill -TERM -- -"$pid"; wait "$pid"; echo "[exit $?]"; echo
  x 'for p in 3000 3001; do curl -s -m 1 -o /dev/null "http://localhost:$p/" && echo "$p answers" || echo "$p: nothing answers"; done'
  echo "== the product's requests"
  x 'grep -o "msg=request.*" "$OUT/product.log"'
  echo "== the password is in neither output"
  x 'grep -cF -- "$ADMIN_PASSWORD" "$OUT/walk.out" "$OUT/product.log"'
  echo "end $(date -u +%FT%TZ)"
}

case $1 in
  checks) checks ;;
  walk) walk ;;
  *) echo "usage: OUT=<dir> $0 checks|walk" >&2; exit 2 ;;
esac
