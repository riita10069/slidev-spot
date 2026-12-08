# Evidence: upgrading a 0.2.0 install to 0.3.0

This report records a real upgrade, run in the sandbox: the v0.2.0 binary made the data, and this tree's binary (0.3.0) then started on
the same data. It covers FR-003 and SC-004 of #85. It says only what was run and seen. Tokens are cut to their prefix (`ssp_…`) and share
link tokens to `<token>`; a line `…` means output left out.

## Where it was run

Run on 2026-12-08 between 02:53:55 and 02:54:13 UTC, at commit `640138a` (ralph: Bump the version to 0.3.0 everywhere it is carried), in
the formica sandbox: Linux, Go 1.26.10, Node v24.22.3, npm 11.19.1, PostgreSQL 15.20 (the rig's postgres service on 127.0.0.1:5432,
user `spot`, trust auth). There is no docker in the sandbox, so the image `ghcr.io/riita10069/slidev-spot:0.2.0` was not tried.

Backends checked: **SQLite** with the volume for files, and **PostgreSQL** with the volume for files. **S3-compatible storage was not
checked**. SSO was off in both runs (no `OIDC_*` variables): admin signed in with the password.

The walk is two scripts kept next to this report: [`run.sh`](upgrade-0.2.0-to-0.3.0/run.sh) starts and stops the binaries and runs the
shell steps, and [`walk.mjs`](upgrade-0.2.0-to-0.3.0/walk.mjs) signs in as admin with the playbook's `e2e/session.mjs` and talks to the
API. `walk.mjs` publishes the decks through the API (`POST /api/decks`) with the playbook's `e2e/publish.mjs`; nothing under `.formica`
was written. Everything quoted below comes from the logs in [`logs/`](upgrade-0.2.0-to-0.3.0/logs), with tokens masked:
`build.out`, `proxy.out` and `npx-rm.out`, and for each backend `old.out`, `new.out` and `delete.out` (the three phases) with the server
logs `old.log`, `new.log` and `new2.log`. The run was made with `OUT=.git/upg030/run2 run.sh sqlite all`, then the same with
`postgres`; both exited 0. In the quoted blocks, paths are shortened: `walk.mjs` and `run.sh` stand for
`docs/investigations/upgrade-0.2.0-to-0.3.0/…`, `bin/slidev-spot` for `/workspace/bin/slidev-spot`, and `state.json` and the server
logs for files under `.git/upg030/run2/<backend>/`.

An earlier run of the same walk, made at 02:45–02:47 UTC while the scripts were being written, gave the same results on both backends;
its logs are not kept here, and nothing below is quoted from it except `proxy.out`, `npx-rm.out` and `worktree.out` (the worktree
and its diff against the proxy's tree), which come from that time. `run.sh` echoes each command with its arguments unquoted (`curl -s -w GET /api/me …`); the commands ran with the
quoting in the script.

## The 0.2.0 source

No v0.2.0 tag is present locally: `git tag -l` lists only `ralph-1` (on this tree's commit), and `git rev-parse -q --verify
"v0.2.0^{commit}"` exits 1. The history is there, so option (b) worked:

```console
$ git log --oneline -S'"version": "0.2.0"' -- cli/package.json
640138a ralph: Bump the version to 0.3.0 everywhere it is carried
1cd33a2 Implement #69 (#70)
exit 0
```

`1cd33a2` set 0.2.0 and `640138a` (this tree) took it out. The Go module proxy, option (c), shows the tag points at that commit
(`proxy.out`):

```console
$ GOPROXY=https://proxy.golang.org go mod download -json github.com/riita10069/slidev-spot@v0.2.0
{
	"Path": "github.com/riita10069/slidev-spot",
	"Version": "v0.2.0",
	…
	"Dir": "/home/sandbox/go/pkg/mod/github.com/riita10069/slidev-spot@v0.2.0",
	…
	"Origin": {
		"VCS": "git",
		"URL": "https://github.com/riita10069/slidev-spot",
		"Hash": "1cd33a2966fb18bd7606bedbb3f494dc38f4ac8c",
		"Ref": "refs/tags/v0.2.0"
	}
}
exit 0
```

So 0.2.0 was built from a worktree of `1cd33a2` (`git worktree add --detach /tmp/spot-0.2.0 1cd33a2`, then `make deps`). That
worktree is the same as the proxy's tree of the tag. Before the build, `worktree.out` logs `diff -r --exclude=.git <module dir>
/tmp/spot-0.2.0` with no output and `exit 0` (02:43 UTC). A re-check after the builds (`worktree-diff.out`, 03:01:59 UTC): `diff -rq`
exited 1, and all 9 lines it printed are `Only in /tmp/spot-0.2.0…` for build outputs (`bin`, `cli/dist`, `internal/web/dist/*`,
`internal/web/cli/slidev-spot.tgz`, `node_modules`); `grep -vc '^Only in /tmp/spot-0.2.0'` counts 0 other lines. Both builds (`build.out`):

```console
$ (cd /tmp/spot-0.2.0 && git rev-parse --short HEAD && make build)
1cd33a2
…
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/slidev-spot ./cmd/slidev-spot
exit 0
$ tar -xzOf /tmp/spot-0.2.0/internal/web/cli/slidev-spot.tgz package/package.json | grep "\"version\""
  "version": "0.2.0",
$ make build
…
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/slidev-spot ./cmd/slidev-spot
exit 0
$ tar -xzOf internal/web/cli/slidev-spot.tgz package/package.json | grep "\"version\""
  "version": "0.3.0",
```

Between `1cd33a2` and this tree, `internal/store` gained only the `DeleteDeck` query (6 lines in each of `sqlite/decks.go` and
`postgres/decks.go`) and tests (`git diff --stat 1cd33a2 HEAD -- internal/store`). No migration was added, so the upgrade has no schema
step.

## The walk

Each backend ran three phases. The environment was the rig's: `PORT=3000`, `DECKS_PORT=3001`, `PUBLIC_URL=http://127.0.0.1:3000`,
`DECKS_URL=http://127.0.0.1:3001`, `ADMIN_USERNAME=admin`, `ADMIN_PASSWORD=formica-playbook-admin`, with a fresh `DATA_DIR`
(`/tmp/upgrade-sqlite`, `/tmp/upgrade-postgres`). The running product was stopped first with `pkill -x slidev-spot`. The decks came
from `sh .formica/playbooks/riita10069__slidev-spot/data/unpack-decks.sh /tmp/slidev-spot-decks`. Before 0.2.0 started, the script
removed npx's cache entry for the tarball URL, so that 0.2.0's CLI was fetched afresh, as on a machine that had used only 0.2.0.

A "view" here is what the app's deck page does: `GET /api/decks/{id}` (or, signed out, `GET /api/shared/<token>`), then the frame URL on
the decks origin, then `POST /api/views` with the view key.

### SQLite, phase 1: data made by 0.2.0 (`sqlite/old.out`)

```console
$ /tmp/spot-0.2.0/bin/slidev-spot > old.log 2>&1 &
healthz 200
time=2026-12-08T02:54:00.254Z level=INFO msg="created the first admin" username=admin
time=2026-12-08T02:54:00.257Z level=INFO msg=ready port=3000 decks_port=3001 public_url=http://127.0.0.1:3000 decks_url=http://127.0.0.1:3001 data_dir=/tmp/upgrade-sqlite database=sqlite files=volume startup_ms=381
$ node walk.mjs seed state.json
signed in as admin at http://127.0.0.1:3000
publish.mjs sales-pitch -> 201 id=8add09c46813e16c version=1
publish.mjs sales-pitch -> 200 id=8add09c46813e16c version=2
publish.mjs design-review -> 201 id=0b2c569d07df31eb version=1
POST /api/decks/8add09c46813e16c/links -> 201 id=1 expiresAt=2026-12-15T02:54:01Z
POST /api/decks/0b2c569d07df31eb/links -> 201 id=2 expiresAt=2026-12-15T02:54:01Z
GET /api/decks/8add09c46813e16c -> 200 title="Lumen Analytics — 導入のご提案" version=2; frame http://127.0.0.1:3001 -> 200 (1341 bytes, sha256 a34937559b4ecdfb); POST /api/views -> 204
GET /api/decks/0b2c569d07df31eb -> 200 title="Cache invalidation design review" version=1; frame http://127.0.0.1:3001 -> 200 (1616 bytes, sha256 5590769b65b1a299); POST /api/views -> 204
signed out GET /api/shared/<token> -> 200 title="Lumen Analytics — 導入のご提案"; frame -> 200 (sha256 a34937559b4ecdfb); POST /api/views -> 204
signed out GET /api/shared/<token> -> 200 title="Cache invalidation design review"; frame -> 200 (sha256 5590769b65b1a299); POST /api/views -> 204
GET /api/decks -> 200, 2 decks: 0b2c569d07df31eb design-review v1, 8add09c46813e16c sales-pitch v2
  8add09c46813e16c: versions [2,1]; stats -> 200 total=2
  0b2c569d07df31eb: versions [1]; stats -> 200 total=2
state written to …/sqlite/state.json
exit 0
$ /tmp/spot-0.2.0/bin/slidev-spot token create --user admin --local --name upgrade
exit 0 -> ssp_…
$ curl -s -o /dev/null -w GET /api/me with the token -> %{http_code}\n -H authorization: Bearer ssp_… http://127.0.0.1:3000/api/me
GET /api/me with the token -> 200
exit 0
$ SLIDEV_SPOT_URL=http://127.0.0.1:3000 SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz search sales --json   (0.2.0's served CLI)
{"decks":[{"id":"8add09c46813e16c","name":"sales-pitch","title":"Lumen Analytics — 導入のご提案","tags":["sales","proposal","営業"],"url":"http://127.0.0.1:3000/decks/8add09c46813e16c"}]}
exit 0
npx cache: 57aff38927fec148: http://127.0.0.1:3000/cli/slidev-spot.tgz 69c381f8ad94b576: vitest
/home/sandbox/.npm/_npx/57aff38927fec148/node_modules/slidev-spot:   "version": "0.2.0",
$ ls /tmp/upgrade-sqlite /tmp/upgrade-sqlite/decks
/tmp/upgrade-sqlite:
decks
slidev-spot.db
slidev-spot.db-shm
slidev-spot.db-wal

/tmp/upgrade-sqlite/decks:
0b2c569d07df31eb
8add09c46813e16c
exit 0
$ pkill -x slidev-spot
stopped: healthz 000
```

As 0.2.0 reports them: 2 decks, sales-pitch with versions 2 and 1, design-review with version 1, a stats total of 2 for each (one view
as admin, one through the share link), two share links, and one personal token. The npx search was there so that npx would cache the
0.2.0 CLI, as it would for a user of 0.2.0.

### SQLite, phase 2: the same data under 0.3.0 (`sqlite/new.out`)

```console
$ bin/slidev-spot > new.log 2>&1 &
healthz 200
time=2026-12-08T02:54:02.749Z level=INFO msg=ready port=3000 decks_port=3001 public_url=http://127.0.0.1:3000 decks_url=http://127.0.0.1:3001 data_dir=/tmp/upgrade-sqlite database=sqlite files=volume startup_ms=23
migration errors in log: 0
$ node walk.mjs check state.json
signed in as admin at http://127.0.0.1:3000
GET /api/decks -> 200, 2 decks: 0b2c569d07df31eb design-review v1, 8add09c46813e16c sales-pitch v2
  8add09c46813e16c: versions [2,1]; stats -> 200 total=2
  0b2c569d07df31eb: versions [1]; stats -> 200 total=2
  8add09c46813e16c: versions same as 0.2.0: true; total same as 0.2.0 (2): true
  0b2c569d07df31eb: versions same as 0.2.0: true; total same as 0.2.0 (2): true
GET /api/decks/8add09c46813e16c -> 200 title="Lumen Analytics — 導入のご提案" version=2; frame http://127.0.0.1:3001 -> 200 (1341 bytes, sha256 a34937559b4ecdfb); POST /api/views -> 204
  frame page same bytes as under 0.2.0: true
GET /api/decks/0b2c569d07df31eb -> 200 title="Cache invalidation design review" version=1; frame http://127.0.0.1:3001 -> 200 (1616 bytes, sha256 5590769b65b1a299); POST /api/views -> 204
  frame page same bytes as under 0.2.0: true
signed out GET /api/shared/<token> -> 200 title="Lumen Analytics — 導入のご提案"; frame -> 200 (sha256 a34937559b4ecdfb); POST /api/views -> 204
signed out GET /api/shared/<token> -> 200 title="Cache invalidation design review"; frame -> 200 (sha256 5590769b65b1a299); POST /api/views -> 204
GET /api/decks -> 200, 2 decks: 0b2c569d07df31eb design-review v1, 8add09c46813e16c sales-pitch v2
  8add09c46813e16c: versions [2,1]; stats -> 200 total=4
  0b2c569d07df31eb: versions [1]; stats -> 200 total=4
  8add09c46813e16c: total 2 -> 4 after 2 more opens
  0b2c569d07df31eb: total 2 -> 4 after 2 more opens
exit 0
$ curl -s -w  <- GET /api/me with the 0.2.0 token -> %{http_code}\n -H authorization: Bearer ssp_… http://127.0.0.1:3000/api/me
{"id":1,"username":"admin","role":"admin","source":"local"}
 <- GET /api/me with the 0.2.0 token -> 200
exit 0
$ SLIDEV_SPOT_URL=http://127.0.0.1:3000 SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 8add09c46813e16c --yes --json
{"error":{"code":"usage","message":"unknown option --yes (see slidev-spot --help)"}}
exit 2
/home/sandbox/.npm/_npx/57aff38927fec148/node_modules/slidev-spot:   "version": "0.2.0",
first delete attempt exit: 2
$ pkill -x slidev-spot
stopped: healthz 000
```

"migration errors in log" is `grep -ci 'migrat\|level=ERROR' new.log`; at that point the log holds only the `ready` line. No
`level=ERROR` or `migrat` line is in any of the six server logs. The new views are counted on top of the old ones (2 → 4), so the
0.2.0 views were kept.

The delete, as a 0.2.0 user would first try it, failed: npx ran the 0.2.0 CLI it had cached by the URL, which has no `delete`. The server
log shows npx asking for the tarball (`GET /cli/slidev-spot.tgz status=200` at 02:54:03.370), but npx did not install it again.
docs/reference.md says this will happen and says to run `npm cache npx rm`.

### SQLite, phase 3: clearing npx's cache and deleting (`sqlite/delete.out`)

0.3.0 was started again on the same data (`new2.log`, `startup_ms=1`), so the 0.2.0 data went through a second start of 0.3.0 too.

```console
$ npm cache npx ls
57aff38927fec148: http://127.0.0.1:3000/cli/slidev-spot.tgz
69c381f8ad94b576: vitest
exit 0
$ npm cache npx rm
npm error code EUSAGE
npm error Please use --force to remove entire npx cache
npm error Manipulates packages and npx cache
exit 1
$ npm cache npx rm 57aff38927fec148
Removing npx key at /home/sandbox/.npm/_npx/57aff38927fec148
exit 0
$ npm cache npx ls
69c381f8ad94b576: vitest
$ SLIDEV_SPOT_URL=http://127.0.0.1:3000 SLIDEV_SPOT_TOKEN=ssp_… npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 8add09c46813e16c --yes --json
{"id":"8add09c46813e16c","deleted":true}
exit 0
/home/sandbox/.npm/_npx/57aff38927fec148/node_modules/slidev-spot:   "version": "0.3.0",
$ node walk.mjs after-delete state.json 8add09c46813e16c
signed in as admin at http://127.0.0.1:3000
deleted 8add09c46813e16c, kept 0b2c569d07df31eb
GET /api/decks/8add09c46813e16c -> 404 {"error":{"code":"not_found","message":"Not found."}}
GET /api/decks/0123456789abcdef (never existed) -> 404 {"error":{"code":"not_found","message":"Not found."}}
signed out GET /api/shared/<token> -> 404 {"error":{"code":"not_found","message":"Not found."}}
GET /api/decks/0b2c569d07df31eb -> 200 title="Cache invalidation design review" version=1; frame http://127.0.0.1:3001 -> 200 (1616 bytes, sha256 5590769b65b1a299); POST /api/views -> 204
signed out GET /api/shared/<token> -> 200 title="Cache invalidation design review"; frame -> 200 (sha256 5590769b65b1a299); POST /api/views -> 204
GET /api/decks -> 200, 1 decks: 0b2c569d07df31eb design-review v1
  0b2c569d07df31eb: versions [1]; stats -> 200 total=6
exit 0
$ ls /tmp/upgrade-sqlite/decks
0b2c569d07df31eb
decks/8add09c46813e16c exists: no
```

The server log (`sqlite/new2.log`) has `msg=request method=DELETE path=/api/decks/8add09c46813e16c status=204`. design-review's total
is 6: 2 under 0.2.0, 2 in phase 2 and 2 here.

### PostgreSQL: the same walk

A fresh database (`dropdb --if-exists spot_upgrade`, then `createdb -h 127.0.0.1 -U spot spot_upgrade`, both exit 0) with
`DATABASE_URL=postgres://spot@127.0.0.1:5432/spot_upgrade?sslmode=disable`, and a fresh `DATA_DIR=/tmp/upgrade-postgres`. The output
had the same shape as on SQLite (`postgres/*.out`); the lines that differ or matter:

```console
$ /tmp/spot-0.2.0/bin/slidev-spot > old.log 2>&1 &
healthz 200
time=2026-12-08T02:54:07.418Z level=INFO msg=ready … data_dir=/tmp/upgrade-postgres database=postgres database_url=postgres://spot@127.0.0.1:5432/spot_upgrade files=volume startup_ms=408
$ node walk.mjs seed state.json
publish.mjs sales-pitch -> 201 id=4cce6d2126bfd2d5 version=1
publish.mjs sales-pitch -> 200 id=4cce6d2126bfd2d5 version=2
publish.mjs design-review -> 201 id=c81be0b811e7fa1c version=1
POST /api/decks/4cce6d2126bfd2d5/links -> 201 id=1 expiresAt=2026-12-15T02:54:08Z
POST /api/decks/c81be0b811e7fa1c/links -> 201 id=2 expiresAt=2026-12-15T02:54:08Z
…
GET /api/decks -> 200, 2 decks: c81be0b811e7fa1c design-review v1, 4cce6d2126bfd2d5 sales-pitch v2
  4cce6d2126bfd2d5: versions [2,1]; stats -> 200 total=2
  c81be0b811e7fa1c: versions [1]; stats -> 200 total=2
GET /api/me with the token -> 200
…
/home/sandbox/.npm/_npx/57aff38927fec148/node_modules/slidev-spot:   "version": "0.2.0",

$ bin/slidev-spot > new.log 2>&1 &
healthz 200
time=2026-12-08T02:54:09.970Z level=INFO msg=ready … database=postgres database_url=postgres://spot@127.0.0.1:5432/spot_upgrade files=volume startup_ms=24
migration errors in log: 0
$ node walk.mjs check state.json
  4cce6d2126bfd2d5: versions same as 0.2.0: true; total same as 0.2.0 (2): true
  c81be0b811e7fa1c: versions same as 0.2.0: true; total same as 0.2.0 (2): true
  frame page same bytes as under 0.2.0: true
  frame page same bytes as under 0.2.0: true
signed out GET /api/shared/<token> -> 200 title="Lumen Analytics — 導入のご提案"; frame -> 200 (sha256 a34937559b4ecdfb); POST /api/views -> 204
signed out GET /api/shared/<token> -> 200 title="Cache invalidation design review"; frame -> 200 (sha256 5590769b65b1a299); POST /api/views -> 204
  4cce6d2126bfd2d5: total 2 -> 4 after 2 more opens
  c81be0b811e7fa1c: total 2 -> 4 after 2 more opens
exit 0
 <- GET /api/me with the 0.2.0 token -> 200
$ … npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 4cce6d2126bfd2d5 --yes --json
{"error":{"code":"usage","message":"unknown option --yes (see slidev-spot --help)"}}
exit 2

$ bin/slidev-spot > new2.log 2>&1 &
$ npm cache npx rm
npm error code EUSAGE
…
exit 1
$ npm cache npx rm 57aff38927fec148
Removing npx key at /home/sandbox/.npm/_npx/57aff38927fec148
exit 0
$ … npx --yes http://127.0.0.1:3000/cli/slidev-spot.tgz delete 4cce6d2126bfd2d5 --yes --json
{"id":"4cce6d2126bfd2d5","deleted":true}
exit 0
/home/sandbox/.npm/_npx/57aff38927fec148/node_modules/slidev-spot:   "version": "0.3.0",
$ node walk.mjs after-delete state.json 4cce6d2126bfd2d5
GET /api/decks/4cce6d2126bfd2d5 -> 404 {"error":{"code":"not_found","message":"Not found."}}
GET /api/decks/0123456789abcdef (never existed) -> 404 {"error":{"code":"not_found","message":"Not found."}}
signed out GET /api/shared/<token> -> 404 {"error":{"code":"not_found","message":"Not found."}}
GET /api/decks/c81be0b811e7fa1c -> 200 title="Cache invalidation design review" version=1; frame http://127.0.0.1:3001 -> 200 (1616 bytes, sha256 5590769b65b1a299); POST /api/views -> 204
signed out GET /api/shared/<token> -> 200 title="Cache invalidation design review"; frame -> 200 (sha256 5590769b65b1a299); POST /api/views -> 204
GET /api/decks -> 200, 1 decks: c81be0b811e7fa1c design-review v1
  c81be0b811e7fa1c: versions [1]; stats -> 200 total=6
exit 0
decks/4cce6d2126bfd2d5 exists: no
```

The server log (`postgres/new2.log`) has `msg=request method=DELETE path=/api/decks/4cce6d2126bfd2d5 status=204`.

## Results

| Check | SQLite | PostgreSQL |
|---|---|---|
| 0.3.0 starts on 0.2.0's data, `/healthz` 200, no migration error in the log | passed | passed |
| admin signs in; `GET /api/decks` lists the old decks with their versions (sales-pitch 2, 1; design-review 1) | passed | passed |
| each old deck opens on the decks origin (200, same bytes as under 0.2.0) | passed | passed |
| the share links open when signed out | passed | passed |
| the 0.2.0 personal token still authenticates (`GET /api/me` 200) | passed | passed |
| the stats totals carried over (2 and 2), and new views add to them | passed | passed |
| delete with the served CLI and the old token: deck 404 (same body as a never-existing id), its share link 404, `decks/<id>/` gone from `DATA_DIR` | passed, after clearing npx's cache | passed, after clearing npx's cache |
| the other deck and its share link still open after the delete | passed | passed |
| S3-compatible storage | not checked | not checked |

**Manual steps**: the server needed none. No migration command, no change to the data directory or the database, no new setting: the
0.3.0 binary started on the 0.2.0 data and served it. The CLI needed one: a machine that had run the 0.2.0 CLI through `npx` kept
running 0.2.0 until its npx cache entry was removed, so `delete` (new in 0.3.0) failed with `unknown option --yes` until then. The
documented `npm cache npx rm` did not work as written on npm 11.19.1; `npm cache npx rm <key>` did.

`make test` passed on this tree after the run (02:55:57–02:56:34 UTC, exit 0: every Go package ok, vitest 378 tests passed, and the
two node test runs 107 and 99 tests with 0 failures; summary in `logs/make-test.out`).

## Found while preparing

- **The documented npx cache command fails.** docs/reference.md (the paragraph on `npx` caching, line 403), docs/releases/v0.2.0.md
  (lines 25 and 53) and docs/releases/v0.1.0.md (lines 35 and 67) say to run `npm cache npx rm` after upgrading the server. On npm
  11.19.1 it exits 1 with `EUSAGE` `Please use --force to remove entire npx cache`. npm's usage line is `npm cache npx rm [<key>...]`;
  `npm cache npx rm <key>`, with the key `npm cache npx ls` prints for the tarball URL, was run here and worked. `--force` was not run.
  Not fixed here: the 0.3.0 release notes (the next plan item) should give a command that works, and docs/reference.md should be
  corrected with them.
- **After the upgrade, `npx` keeps running the old CLI.** This is documented behaviour, not a bug in slidev-spot, but it is the one thing
  a 0.2.0 user has to do by hand to use `delete`, so the release notes should say it next to the delete command.

## Proposal: v0.3.0 data for the playbook

The playbook's "前の版から上げる" section keeps the data directory an earlier release made as `data/<version>-data.tgz.b64`, so that a
release or migration Issue can start the new binary on old data. Today it has only `v0.1.0-data.tgz.b64`; there is no
`v0.2.0-data.tgz.b64`, which is why this run built 0.2.0 from its tag. After 0.3.0 is released, a person should add
`data/v0.3.0-data.tgz.b64`: build the v0.3.0 tag, start it with the rig's environment on an empty `DATA_DIR`, publish sales-pitch twice
and design-review once, add a share link, open each deck (as `walk.mjs seed` does), and pack `DATA_DIR`. The README's table should name
the commit and what the data holds. Builders cannot do this: `.formica` is the fixed layer.
