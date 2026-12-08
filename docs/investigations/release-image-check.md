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

The sandbox has no docker, so the image was not built or booted here. The check is now wired into `ci.yml` (job
`release-image`) and `release.yml`; see [The check on CI and in the release](#the-check-on-ci-and-in-the-release) below.
The real boot of an image under this check is not seen anywhere yet; it will first be seen on CI. On 2026-12-08:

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

## The check on CI and in the release

The check now runs in two workflows. Neither adds an action, a `continue-on-error` or an `|| true`; both use the
already pinned `actions/checkout`, `actions/setup-node` (node 24), `docker/setup-buildx-action` and
`docker/build-push-action`.

- `ci.yml`, a new job `release-image` (ubuntu-24.04, 15 minutes, `contents: read` as the whole file): its step `changes`
  says `run=true` on every push to main, and on a pull request whose `git diff --name-only "$BASE_SHA" HEAD` (with
  `BASE_SHA` from `github.event.pull_request.base.sha` in the step's environment) names the Dockerfile, `.dockerignore`,
  `go.mod`/`go.sum`, the Makefile, `cmd/`, `internal/`, `ui/`, `cli/`, `test/e2e/tools/smoke.ts`,
  `test/e2e/tools/release-image-check.sh`, `test/e2e/fixtures/onboarding/` or `ci.yml`/`release.yml`; any other pull
  request gets one `Release-image check: skipped` line in its job summary. Then it builds `slidev-spot:local` (loaded, not
  pushed, reading the e2e job's gha cache) and runs `sh test/e2e/tools/release-image-check.sh slidev-spot:local`.
- `release.yml`: the build job loads the image it builds and runs `Boot and check the image` on `$IMAGE:$VERSION`, on the
  pull request dry run and on a tag; publish-image builds the image loaded and not pushed, checks it, and only then runs
  the unchanged `Build and push the image` from the same builder. The check's three files are added to the pull request
  paths.

### The release.yml diff

`git diff -- .github/workflows/release.yml`, against this branch's base `14cd60f`:

```diff
diff --git a/.github/workflows/release.yml b/.github/workflows/release.yml
index b5f63ab..d085719 100644
--- a/.github/workflows/release.yml
+++ b/.github/workflows/release.yml
@@ -4,13 +4,25 @@
 # for an approval. The CLI is not published anywhere: every server serves its
 # own copy at /cli/slidev-spot.tgz.
 #
-# On a pull request that touches this file, the Dockerfile or cli/, only the
-# build job runs, as a dry run: it builds the image without pushing it and
-# builds and tests the CLI. On a v* tag, the build job runs the same and
-# checks that the tag is v + cli/package.json's version; then publish-image
-# pushes the image (packages: write) and, after it, github-release creates
-# the release for the tag (contents: write). Each job gets only the write
-# permission it needs.
+# On a pull request that touches this file, the Dockerfile, cli/ or the
+# release-image check, only the build job runs, as a dry run: it builds the
+# image without pushing it, boots it and checks it, and builds and tests the
+# CLI. On a v* tag, the build job runs the same and checks that the tag is
+# v + cli/package.json's version; then publish-image pushes the image
+# (packages: write) and, after it, github-release creates the release for the
+# tag (contents: write). Each job gets only the write permission it needs.
+#
+# The release-image check (test/e2e/tools/release-image-check.sh) boots the
+# built image as the README's Quick start does, on loopback ports with a
+# fresh volume and a generated admin password, waits for /healthz and runs
+# the smoke check (test/e2e/tools/smoke.ts) against it: the UI, signing in,
+# a token, publishing test/e2e/fixtures/onboarding and reading it on the
+# decks origin. It fails closed: in the build job a failed check fails the
+# job, and publish-image needs build; in publish-image the image is built
+# and loaded first, checked, and only then pushed, from the same builder, so
+# the image pushed is the image checked, and github-release needs
+# publish-image. A failed check in either job therefore pushes nothing to
+# ghcr.io and creates no GitHub release.
 name: release
 on:
   push:
@@ -20,6 +32,9 @@ on:
       - .github/workflows/release.yml
       - Dockerfile
       - cli/**
+      - test/e2e/tools/smoke.ts
+      - test/e2e/tools/release-image-check.sh
+      - test/e2e/fixtures/onboarding/**
 permissions:
   contents: read
 concurrency:
@@ -64,11 +79,14 @@ jobs:
             echo "tags=$IMAGE:$version,$IMAGE:latest"
           } >> "$GITHUB_OUTPUT"
       - uses: docker/setup-buildx-action@e468171a9de216ec08956ac3ada2f0791b6bd435 # v3.11.1
+      # Loaded into the runner's docker, so that it can be booted and checked
+      # below.
       - name: Build the image (not pushed)
         uses: docker/build-push-action@263435318d21b8e681c14492fe198d362a7d2c83 # v6.18.0
         with:
           context: .
           platforms: linux/amd64
+          load: true
           push: false
           tags: ${{ steps.version.outputs.tags }}
           labels: |
@@ -83,6 +101,12 @@ jobs:
           node-version: 24
           # No dependency cache in a release build.
           package-manager-cache: false
+      # A failed check fails this job, so neither publish-image nor
+      # github-release runs.
+      - name: Boot and check the image
+        env:
+          VERSION: ${{ steps.version.outputs.version }}
+        run: sh test/e2e/tools/release-image-check.sh "$IMAGE:$VERSION"
       - name: CLI build and tests
         working-directory: cli
         run: |
@@ -109,8 +133,39 @@ jobs:
           ACTOR: ${{ github.actor }}
         run: printf '%s' "$TOKEN" | docker login ghcr.io --username "$ACTOR" --password-stdin
       - uses: docker/setup-buildx-action@e468171a9de216ec08956ac3ada2f0791b6bd435 # v3.11.1
-      # The build job's build again, now pushed: every layer comes from its
-      # gha cache unless a base image tag in the Dockerfile moved in between.
+      - uses: actions/setup-node@48b55a011bda9f5d6aeb4c2d9c7362e8dae4041e # v6.4.0
+        with:
+          node-version: 24
+          # No dependency cache in a release build; the check runs smoke.ts
+          # with node's built-in modules only.
+          package-manager-cache: false
+      # The build job's build again, loaded into the runner's docker and not
+      # pushed: every layer comes from its gha cache unless a base image tag
+      # in the Dockerfile moved in between. This is the image checked and
+      # then pushed below.
+      - name: Build the image (loaded, not pushed)
+        uses: docker/build-push-action@263435318d21b8e681c14492fe198d362a7d2c83 # v6.18.0
+        with:
+          context: .
+          platforms: linux/amd64
+          load: true
+          push: false
+          tags: ${{ needs.build.outputs.tags }}
+          labels: |
+            org.opencontainers.image.source=https://github.com/${{ github.repository }}
+            org.opencontainers.image.licenses=Apache-2.0
+            org.opencontainers.image.version=${{ needs.build.outputs.version }}
+            org.opencontainers.image.revision=${{ github.sha }}
+          cache-from: type=gha,scope=release
+      # A failed check fails this job before anything is pushed, and
+      # github-release, which needs this job, does not run.
+      - name: Boot and check the image
+        env:
+          VERSION: ${{ needs.build.outputs.version }}
+        run: sh test/e2e/tools/release-image-check.sh "$IMAGE:$VERSION"
+      # The same build again, now pushed. It reuses the same builder (the one
+      # setup-buildx-action made above), so every layer is a cache hit of the
+      # image just checked.
       - name: Build and push the image
         uses: docker/build-push-action@263435318d21b8e681c14492fe198d362a7d2c83 # v6.18.0
         with:
```

### Why a failed check stops both ghcr.io and the GitHub release (SC-004)

A failed check exits non-zero (1 for a failed boot or smoke check, 2 for a usage error), which fails its step, and a
failed step fails its job, since nothing marks it `continue-on-error` or hides its status. In the build job that stops
publish-image, which `needs: build`. In publish-image the check runs after the image is built and loaded and before
`Build and push the image`, so a failed check stops the job before anything reaches ghcr.io. github-release
`needs: [build, publish-image]`, and a job whose needed job failed is skipped, so no GitHub release is made either. The
push step builds again from the same builder and the same inputs, so its layers are cache hits of the image just
checked; the image pushed is the image checked. (A base image tag that moved between the build job and publish-image
changes both of publish-image's builds alike, and its check then sees the moved base.)

### What was checked here, and what was not (SC-003)

The sandbox has no docker and no GitHub Actions runner, so neither workflow ran here, and the `ci.yml` job
`release-image` has not been seen on CI yet. It will first run on this change's pull request; since the change edits
`.github/workflows`, it needs a Code Owner's approval before it can be merged. On 2026-12-08:

- Both files were checked with actionlint 1.7.12, installed outside the repository
  (`GOBIN=/tmp/gobin go install github.com/rhysd/actionlint/cmd/actionlint@latest`), which parses them as YAML and checks
  the workflow syntax, the expressions and the step outputs. shellcheck is not in the sandbox, so actionlint did not lint
  the `run:` scripts.

```text
start 2026-12-08T08:13:31Z
$ /tmp/gobin/actionlint .github/workflows/ci.yml .github/workflows/release.yml
v1.7.12
[exit 0]
shellcheck: not on PATH
```

- [`release-image-check/changes-step-test.sh`](release-image-check/changes-step-test.sh) takes the `changes` step's
  script out of `ci.yml` as it is and runs it under GitHub's `bash --noprofile --norc -eo pipefail` with a fake `git`
  that prints a list of files: a push, files that touch the image and files that do not (`smoke.test.ts`, another
  workflow, `docs/Dockerfile.md`), a 200,001-line diff whose first line matches, and a `git diff` that fails (the step
  fails, exit 128). Its whole output:

```text
event=push files=(0 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=README.md docs/x.md (2 lines) -> exit 0 output=[run=false] summary=[### Release-image check: skipped (this pull request changes nothing that goes into the image or the check)]
event=pull_request files=docs/x.md Dockerfile (2 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=.dockerignore (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=go.sum (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=internal/x/y.go (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=ui/src/a.vue (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=test/e2e/tools/smoke.ts (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=test/e2e/tools/smoke.test.ts (1 lines) -> exit 0 output=[run=false] summary=[### Release-image check: skipped (this pull request changes nothing that goes into the image or the check)]
event=pull_request files=test/e2e/fixtures/onboarding/slides.md (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=.github/workflows/release.yml (1 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=.github/workflows/other.yml (1 lines) -> exit 0 output=[run=false] summary=[### Release-image check: skipped (this pull request changes nothing that goes into the image or the check)]
event=pull_request files=docs/Dockerfile.md (1 lines) -> exit 0 output=[run=false] summary=[### Release-image check: skipped (this pull request changes nothing that goes into the image or the check)]
event=pull_request files=Makefile docs/file-1.md docs/file-2.md docs/file-3.md docs/f(200001 lines) -> exit 0 output=[run=true] summary=[]
fatal: bad object abc123
event=pull_request files=Dockerfile (1 lines) -> exit 128 output=[] summary=[]
git calls:
     14 git diff --name-only abc123 HEAD
exit 0
```

- The same script on a copy of `ci.yml` whose grep reads `printf "%s\n" "$changed"` through a pipe instead of the
  here-string: the 200,001-line diff then says `run=false` (grep exits at its first match, `printf` gets SIGPIPE and
  pipefail makes the `if` false), while the short list with the Dockerfile still says `run=true`. The copy, the diff and the lines of that run that
  name `Makefile` or `Dockerfile`:

```text
$ mutation: grep reads printf "%s\n" "$changed" through a pipe instead of the here-string
205c205
<             if grep -Eq '^(Dockerfile|\.dockerignore|go\.(mod|sum)|Makefile|cmd/|internal/|ui/|cli/|test/e2e/tools/(smoke\.ts|release-image-check\.sh)|test/e2e/fixtures/onboarding/|\.github/workflows/(ci|release)\.yml)' <<< "$changed"; then
---
>             if printf "%s\n" "$changed" | grep -Eq '^(Dockerfile|\.dockerignore|go\.(mod|sum)|Makefile|cmd/|internal/|ui/|cli/|test/e2e/tools/(smoke\.ts|release-image-check\.sh)|test/e2e/fixtures/onboarding/|\.github/workflows/(ci|release)\.yml)'; then
event=pull_request files=docs/x.md Dockerfile (2 lines) -> exit 0 output=[run=true] summary=[]
event=pull_request files=Makefile docs/file-1.md docs/file-2.md docs/file-3.md docs/f(200001 lines) -> exit 0 output=[run=false] summary=[### Release-image check: skipped (this pull request changes nothing that goes into the image or the check)]
event=pull_request files=Dockerfile (1 lines) -> exit 128 output=[] summary=[]
```
