# Release-image check

A check that a built slidev-spot really serves what a user and the CLI reach, from the outside: `make smoke`
(`test/e2e/tools/smoke.ts`). This report records how it was checked in the sandbox.

## The smoke check

`node test/e2e/tools/smoke.ts <app-url> <decks-url>` (or `make smoke`, with `SMOKE_APP_URL` default
`http://localhost:3000` and `SMOKE_DECKS_URL` default `http://localhost:3001`) runs these steps against a running
product, each request with a 15 s timeout and no redirect followed except the one below:

1. **app**: `GET <app>/` serves the UI's `index.html` (200, `text/html`, `<div id="app">`). Signed out, the server
   answers `/` with 302 to `/signin`, as a browser sees it; the check follows that one redirect, only on the app's origin,
   and expects the UI there.
2. **sign-in as admin**: `POST /api/session` with `ADMIN_USERNAME` (default `admin`) and `ADMIN_PASSWORD`, both from the
   environment only, answers 204 with a session cookie.
3. **create a token**: `POST /api/tokens` with the cookie and `Origin` answers 201 with a token.
4. **list decks**, **publish**, **read the deck**: with `Authorization: Bearer <token>`, as the CLI sends it,
   `GET /api/decks` lists decks, `POST /api/decks` publishes `test/e2e/fixtures/onboarding` (its `slides.md` and a gzip
   tar of its `dist`, made in node) and `GET /api/decks/{id}` gives the `frameUrl`.
5. **deck origin**: `GET <decks-url>` with the `frameUrl`'s path and grant serves the fixture's `Welcome aboard`. The
   origin is the argument's, not the `frameUrl`'s, so a wrong decks URL fails.
6. **clean up**: the deck, the token and the session are deleted again, also after a failed step; after passed checks a
   failed clean-up fails the run.

It prints one `smoke: ok <step>: ...` line per step, or one `smoke: <step>: <reason>` line on stderr and exits 1 at the
first failure (2 for a usage error or a missing `ADMIN_PASSWORD`). A network failure is named by its error code only, the
decks URL is printed without its query, and no line holds the password, the cookie, the token or the grant.
`test/e2e/tools/smoke.test.ts` covers the passing run and each failure with a fake `fetch`, without network.

## The sandbox walk

[`release-image-check/smoke-walk.sh`](release-image-check/smoke-walk.sh) ran the walk once, from 07:28:32 to 07:28:36 UTC
on 2026-12-08, on this branch's working tree: it started `make run` with the README's environment (`PUBLIC_URL`
`http://localhost:3000`, `DECKS_URL` `http://localhost:3001`, `ADMIN_USERNAME=admin`, a fresh `DATA_DIR` and empty
`OIDC_*`) and a password generated in the script, which is only ever named as `$ADMIN_PASSWORD`. Its whole output follows,
unchanged; each command is printed as it ran (`$ ...`), followed by its output and `[exit <status>]`. Under `make` a failed
`smoke.ts` shows as make's `Error 1` (smoke.ts's exit 1) and make's own exit status 2.

<details>
<summary>The whole output of smoke-walk.sh</summary>

```text
start 2026-12-08T07:28:32Z
$ for p in 3000 3001 3999; do curl -s -m 1 -o /dev/null "http://localhost:$p/" && echo "$p answers" || echo "$p: nothing answers"; done
3000: nothing answers
3001: nothing answers
3999: nothing answers
[exit 0]

$ export ADMIN_PASSWORD=$(node -e 'process.stdout.write(require("crypto").randomBytes(18).toString("base64url"))')
[exit 0]

$ export DATA_DIR=$(mktemp -d /tmp/smoke-data-XXXXXX)
[exit 0]

$ PUBLIC_URL=http://localhost:3000 DECKS_URL=http://localhost:3001 ADMIN_USERNAME=admin OIDC_ISSUER= OIDC_CLIENT_ID= OIDC_CLIENT_SECRET= setsid make run > "$OUT/product.log" 2>&1 &
$ for i in $(seq 120); do curl -sf -m 1 -o /dev/null http://localhost:3000/healthz && break; sleep 0.5; done; curl -s -m 2 -o /dev/null -w "healthz %{http_code}\n" http://localhost:3000/healthz
healthz 200
[exit 0]

== SC-001
$ make smoke
node test/e2e/tools/smoke.ts 'http://localhost:3000' 'http://localhost:3001'
smoke: ok app: GET http://localhost:3000/ serves the UI via /signin
smoke: ok sign-in as admin: POST /api/session as admin
smoke: ok create a token: POST /api/tokens made token 1
smoke: ok list decks: GET /api/decks with the token lists 0
smoke: ok publish: POST /api/decks made deck 1b820588a4d80e51 version 1
smoke: ok read the deck: GET /api/decks/1b820588a4d80e51 gives a frameUrl
smoke: ok deck origin: GET http://localhost:3001/ serves the deck
smoke: ok clean up: deleted the deck, the token and the session
[exit 0]

== SC-002
$ make smoke SMOKE_DECKS_URL=http://localhost:3999
node test/e2e/tools/smoke.ts 'http://localhost:3000' 'http://localhost:3999'
smoke: ok app: GET http://localhost:3000/ serves the UI via /signin
smoke: ok sign-in as admin: POST /api/session as admin
smoke: ok create a token: POST /api/tokens made token 2
smoke: ok list decks: GET /api/decks with the token lists 0
smoke: ok publish: POST /api/decks made deck 54b44987529b30a2 version 1
smoke: ok read the deck: GET /api/decks/54b44987529b30a2 gives a frameUrl
smoke: deck origin: GET http://localhost:3999/ failed: ECONNREFUSED
make: *** [Makefile:132: smoke] Error 1
[exit 2]

$ ADMIN_PASSWORD=wrong make smoke
node test/e2e/tools/smoke.ts 'http://localhost:3000' 'http://localhost:3001'
smoke: ok app: GET http://localhost:3000/ serves the UI via /signin
smoke: sign-in as admin: POST /api/session answered 401 invalid_credentials
make: *** [Makefile:132: smoke] Error 1
[exit 2]

$ kill -TERM -- -$pid; wait $pid   (pid 13058: setsid make run)
[exit 143]

$ for p in 3000 3001; do curl -s -m 1 -o /dev/null "http://localhost:$p/" && echo "$p answers" || echo "$p: nothing answers"; done
3000: nothing answers
3001: nothing answers
[exit 0]

$ make smoke
node test/e2e/tools/smoke.ts 'http://localhost:3000' 'http://localhost:3001'
smoke: app: GET http://localhost:3000/ failed: ECONNREFUSED
make: *** [Makefile:132: smoke] Error 1
[exit 2]

== the product's requests
$ grep -o "msg=request.*" "$OUT/product.log"
msg=request method=GET path=/ status=302 ms=0
msg=request method=GET path=/signin status=200 ms=0
msg=request method=POST path=/api/session status=204 ms=180
msg=request method=POST path=/api/tokens status=201 ms=0
msg=request method=GET path=/api/decks status=200 ms=0
msg=request method=POST path=/api/decks status=201 ms=6
msg=request method=GET path=/api/decks/1b820588a4d80e51 status=200 ms=0
msg=request method=DELETE path=/api/decks/1b820588a4d80e51 status=204 ms=0
msg=request method=DELETE path=/api/tokens/1 status=204 ms=0
msg=request method=DELETE path=/api/session status=204 ms=0
msg=request method=GET path=/ status=302 ms=0
msg=request method=GET path=/signin status=200 ms=0
msg=request method=POST path=/api/session status=204 ms=180
msg=request method=POST path=/api/tokens status=201 ms=0
msg=request method=GET path=/api/decks status=200 ms=0
msg=request method=POST path=/api/decks status=201 ms=0
msg=request method=GET path=/api/decks/54b44987529b30a2 status=200 ms=0
msg=request method=DELETE path=/api/decks/54b44987529b30a2 status=204 ms=1
msg=request method=DELETE path=/api/tokens/2 status=204 ms=0
msg=request method=DELETE path=/api/session status=204 ms=0
msg=request method=GET path=/ status=302 ms=0
msg=request method=GET path=/signin status=200 ms=0
msg=request method=POST path=/api/session status=401 ms=179
[exit 0]

== the password is in neither output
$ grep -cF -- "$ADMIN_PASSWORD" "$OUT/walk.out" "$OUT/product.log"
/workspace/.git/formica-90/walk.out:0
/workspace/.git/formica-90/product.log:0
[exit 1]

end 2026-12-08T07:28:36Z
```

</details>

## SC-001

`make smoke` against the product passed: eight `smoke: ok` lines and exit 0. The product's log shows each request to the
app with the status the check expected, the three `DELETE`s of the clean-up among them (`DELETE /api/decks/1b820588a4d80e51`,
`DELETE /api/tokens/1` and `DELETE /api/session`, each 204). The decks origin logs no requests, so its 200 with the
fixture's `Welcome aboard` is shown by the check's `deck origin` line only.

```text
$ make smoke
node test/e2e/tools/smoke.ts 'http://localhost:3000' 'http://localhost:3001'
smoke: ok app: GET http://localhost:3000/ serves the UI via /signin
smoke: ok sign-in as admin: POST /api/session as admin
smoke: ok create a token: POST /api/tokens made token 1
smoke: ok list decks: GET /api/decks with the token lists 0
smoke: ok publish: POST /api/decks made deck 1b820588a4d80e51 version 1
smoke: ok read the deck: GET /api/decks/1b820588a4d80e51 gives a frameUrl
smoke: ok deck origin: GET http://localhost:3001/ serves the deck
smoke: ok clean up: deleted the deck, the token and the session
[exit 0]
```

## SC-002

Three failing runs, each with a non-zero exit and one `smoke:` failure line:

| Run | The failure line | Exit |
|---|---|---|
| `make smoke SMOKE_DECKS_URL=http://localhost:3999` | `smoke: deck origin: GET http://localhost:3999/ failed: ECONNREFUSED` | smoke.ts 1, make 2 |
| `ADMIN_PASSWORD=wrong make smoke` | `smoke: sign-in as admin: POST /api/session answered 401 invalid_credentials` | smoke.ts 1, make 2 |
| `make smoke` with the product stopped | `smoke: app: GET http://localhost:3000/ failed: ECONNREFUSED` | smoke.ts 1, make 2 |

The run with the wrong decks URL still cleaned up after itself: the product's log has `DELETE /api/decks/54b44987529b30a2`,
`DELETE /api/tokens/2` and `DELETE /api/session`, each 204. The run with the wrong password made nothing to clean up.

The last command of the walk, `grep -cF -- "$ADMIN_PASSWORD"`, counted 0 lines with the password in the walk's output (all
of it up to that command) and in the product's log.
