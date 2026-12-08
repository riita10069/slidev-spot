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

## The release-image check

`sh test/e2e/tools/release-image-check.sh <image>` (or `make image-check`, which builds `slidev-spot:local` first unless
`E2E_SKIP_BUILD=1`) boots a built image the way the README's Quick start does and runs the smoke check above against it:

1. It stops with one line when `docker info` fails (docker is not reachable) or `docker image inspect <image>` fails.
   `make image-check` asks `docker info` itself before it builds, so without docker it stops with its own one
   `image-check: docker is not reachable ...` line (followed by make's `Error 1` line) instead of the shell's
   `docker: not found`.
2. It makes the admin password with node's `crypto.randomBytes(24)` in base64url (32 characters) and keeps it in a shell
   variable. On GitHub Actions (`GITHUB_ACTIONS=true`) it prints `::add-mask::<password>` first; it never prints it
   otherwise.
3. The container and its volume are both named `slidev-spot-check-<pid>-<8 hex>`. An `EXIT` trap removes them
   (`docker rm -f`, `docker volume rm -f`) however the run ends, after printing `docker logs` of the container when the run
   failed and the container exists, and keeps the run's exit status; a removal that fails adds one more line unless
   `docker inspect` or `docker volume inspect` then says there is no such container, volume or object (a daemon that cannot
   be reached, which may say `no such host`, does not count), so a `docker run` that
   made neither leaves its one line only, while a removal that left something or a daemon lost before the clean-up is
   reported; `INT` and `TERM` exit with 130 and 143, which the trap keeps. (The plan said
   `trap cleanup EXIT INT TERM`; with dash a cleanup run from the `INT` trap would read `$?` of the interrupted command,
   which can be 0, so the signals exit with their own status and the `EXIT` trap cleans up.)
4. `docker run -d` publishes `127.0.0.1:${CHECK_APP_PORT:-3000}:3000` and `127.0.0.1:${CHECK_DECKS_PORT:-3001}:3001`
   with `-v <volume>:/data` and `-e PUBLIC_URL -e DECKS_URL -e ADMIN_USERNAME -e ADMIN_PASSWORD`: names only, the values
   are set for that one command in its environment (`PUBLIC_URL=http://localhost:3000`, `DECKS_URL=http://localhost:3001`
   and `ADMIN_USERNAME=admin` with the default ports, as in the Quick start).
5. It polls `curl -sf -m 2 -o /dev/null http://localhost:<app>/healthz` once a second up to `CHECK_HEALTH_TIMEOUT`
   seconds (default 90), and stops at once when `docker inspect -f '{{.State.Running}}'` no longer says `true`.
6. It runs `node test/e2e/tools/smoke.ts http://localhost:<app> http://localhost:<decks>` with `ADMIN_USERNAME` and
   `ADMIN_PASSWORD` in that command's environment only, exits with its status and prints
   `release-image-check: <image> booted and passed the smoke check` when it passed. `CHECK_SMOKE` replaces the smoke
   command for the unit test.

`test/e2e/tools/release-image-check.test.ts` (16 tests, part of `make test`) runs the script and `make image-check` with a
fake `docker`, `curl` and smoke command on `PATH` that note their arguments and the `ADMIN_PASSWORD` they got in their
environment, with no network, no docker and no sleep. It checks that both `-p` are on `127.0.0.1` and nothing names
`0.0.0.0`; that `-e` names the four variables only and the password (at least 24 base64url characters, the same for docker
and the smoke command, different in two runs, as are the names) is in no argument and no output, except the one
`::add-mask::` line on GitHub Actions; that `docker rm -f` and `docker volume rm -f` of the run's names follow a passing
smoke check, a failing one (whose status is kept, after the container's log), a failing `docker run` (also one that made no
container or volume, after which stderr is docker's error and the one `release-image-check:` line only), an exited container
and a `/healthz` timeout; that an exited container, a timeout, a missing image and an unreachable docker each fail with one
`release-image-check:` line; and that `make image-check` builds `slidev-spot:local` and checks it, skips the build with
`E2E_SKIP_BUILD=1`, and stops before building when docker is not reachable. Mutating the script (a bare `-p` port, no
`EXIT` trap, `-e ADMIN_PASSWORD=<password>`, a 4-character password, ignoring `State.Running`, no `docker volume rm`)
made 1 to 5 of the 13 tests it had then fail each time (2, 5, 2, 1, 1 and 5), and all 13 passed again on the restored
script; the 14th test was added after a review. Two more tests, also after a review, check that a `docker rm -f` or
`docker volume rm -f` that leaves the container or the volume behind adds its `... failed` line and keeps the run's status,
and that both lines show when the daemon is lost before the clean-up (`Cannot connect to the Docker daemon` and
`dial tcp: lookup daemon.invalid: no such host`, the latter added after a third review: the earlier pattern `*no such*`
made it fail); dropping either `say` or treating every failed
inspect as "gone" made 2, 2 and 1 of the 16 tests fail, and all 16 passed again on the restored script.

### What ran in the sandbox

The sandbox has no docker, so the image was not built or booted here. No CI job runs `make image-check` yet (wiring it
into `ci.yml` and `release.yml` is the next step of #90), so the real boot of an image under this check is not seen
anywhere yet; it will first be seen on CI. On 2026-12-08:

- `go clean -testcache` then `make test`, 08:03:46 to 08:05:14 UTC, exit 0 (`test/e2e`'s unit tests: 136 passed, 0 failed,
  the 16 above among them).
- From 07:57:29 UTC, each command printed as it ran, its output and its exit status:

```text
$ command -v docker || echo "docker: not on PATH"
docker: not on PATH
[exit 0]

$ make image-check
image-check: docker is not reachable (docker info failed), so slidev-spot:local cannot be built or checked here
make: *** [Makefile:143: image-check] Error 1
[exit 2]

$ E2E_SKIP_BUILD=1 make image-check
image-check: docker is not reachable (docker info failed), so slidev-spot:local cannot be built or checked here
make: *** [Makefile:143: image-check] Error 1
[exit 2]

$ sh test/e2e/tools/release-image-check.sh slidev-spot:local
release-image-check: docker is not reachable (docker info failed), so slidev-spot:local cannot be checked here
[exit 1]
```
