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

- **Release checks (below): no bug found.** The delete walk noted two small things that are not failures of the charter: after a
  delete the deck list shows no message that the deck was deleted (the deck is just gone from it), and npx's spinner leaves `\|`
  characters on the terminal before the CLI's `[y/N]` question (from npx, as far as the walker could tell; not checked further).
- **Proposed issues from the first-visit and ai-agent walks** (both charters recorded as passed after the release checks, by helper
  agents; not checked further here, no logs kept beyond their reports). (1) On the deck page the team-theme deck showed only a thin dark
  band of text at the top of a white frame, both when the CLI built it and from the playbook's prebuilt `dist/`, so the CLI build is not
  the cause; whether the deck's own theme or the frame is at fault is not known. (2) After following a tag link from a deck page the
  list opened scrolled by about 12 px with the header cut off (`ui/src` has no router `scrollBehavior`). (3) Two decks with the same
  title show no owner in the list or in MCP `search_decks`; in `search_decks` only the `deck_id` tells them apart. (4) The search excerpt of sales-pitch
  starts with the speaker note rather than slide text.
- **Proposed playbook fix: the delete charter's steps 6 and 7 conflict.** Step 6 has the walker delete a deck on the Japanese screen,
  and step 7 then expects the Usage tab's delete count to rise by exactly two, so a walk that does both sees three. The fixed layer is
  for a person to change; step 7 could count the decks deleted in the steps instead.

## Proposal: v0.3.0 data for the playbook

The playbook's "前の版から上げる" section keeps the data directory an earlier release made as `data/<version>-data.tgz.b64`, so that a
release or migration Issue can start the new binary on old data. Today it has only `v0.1.0-data.tgz.b64`; there is no
`v0.2.0-data.tgz.b64`, which is why this run built 0.2.0 from its tag. After 0.3.0 is released, a person should add
`data/v0.3.0-data.tgz.b64`: build the v0.3.0 tag, start it with the rig's environment on an empty `DATA_DIR`, publish sales-pitch twice
and design-review once, add a share link, open each deck (as `walk.mjs seed` does), and pack `DATA_DIR`. The README's table should name
the commit and what the data holds. Builders cannot do this: `.formica` is the fixed layer.

## Release checks

The checks on the release head, run on 2026-12-08 between 03:24 and 03:52 UTC at commit `bb3fd73` (ralph: Write docs/releases/v0.3.0.md
and link it from both READMEs), in the same sandbox, with the rig's environment (`TEST_DATABASE_URL` for the rig's PostgreSQL,
`TEST_S3_*` for its `rclone serve s3`). The outputs are in [`logs/release/`](upgrade-0.2.0-to-0.3.0/logs/release); the full make logs
are not kept, only their pass lines (`checks.out`). **A person still has to push the `v0.3.0` tag after the merge**: `.github/workflows/release.yml`
builds and pushes the image on a `v*` tag and fails unless the tag is `v` plus `cli/package.json`'s version (`v0.3.0` here); builders do
not push tags.

### Tests

| Command | Result | Time |
|---|---|---|
| `make test` (after `go clean -testcache`, 03:36:48–03:38:15) | exit 0: all 14 Go packages `ok`, vitest `Tests 378 passed (378)` in 33 files, node test runs `pass 107` / `fail 0` and `pass 99` / `fail 0` | 87 s |
| `make storybook` (03:32:40–03:32:43) | exit 0, `Storybook build completed successfully` | 3 s |
| `make test-integration` (03:32:43–03:33:50) | exit 0: `test/integration` `ok` on sqlite/volume, postgres/volume, sqlite/s3 and postgres/s3, and the PostgreSQL store and S3 deck-file packages `ok` | 67 s |

A first `make test` at 03:32:02 (exit 0, 38 s) took the Go results from the test cache, so it was run again with the cache cleared; the
line above is that second run. The S3 package's 0.04 s (`checks.out`) is a real run: `go test -v` of it, run again at 03:52 with the rig's environment
(`s3-verbose.out`, `ok` in 0.034 s), lists `--- PASS` for `TestFilesContract`, `TestPingMissingBucket` and `TestPingErrorHasNoKeys`.

### The playbook steps

The product was the rig's launch (`make run` on an empty `DATA_DIR`, with the twin IdP), up since 03:23:06 UTC.

- **health** (`health.out`): `curl http://127.0.0.1:3000/healthz` gave `ok 200`.
- **measure** (`measure.out`): `sh .formica/playbooks/riita10069__slidev-spot/e2e/measure.sh http://127.0.0.1:3000` printed
  `MEASURE image=22.0MB_contents healthz_ms=4 deck_open_ms=unknown`, exit 0. On a running product `healthz_ms` is one `/healthz`
  round trip, not the startup, and without a deck URL `deck_open_ms` is `unknown`; the startup and deck-open seconds below come from the
  rig's ready line and from `make e2e`.
- **home-loads**: the browser opened `/` by hand, which went to the sign-in page with the `slidev-spot` name, the SSO
  button and the password form; the console had no errors. The rig's `verify` then ran health, measure and home-loads itself (all
  passed, with unit, storybook and backends, `verify.out`; it took the home-loads screenshot at 03:50 UTC, kept as `screens/home.webp`).
- **The delete charter** (`manual/delete.md`, walked by a helper in the browser, with the API, MCP and the served CLI, 03:24–03:31 UTC;
  recorded as passed). The helper kept no command logs: its report is in `delete-walk.md` and its screenshots in `screens/`.
  Aiko (SSO) published deck 1 twice and deck 2 once, both for everyone signed in, with share links to deck 1's latest and first version;
  Ben opened both links. Ben's deck page had no Delete deck; `DELETE /api/decks/<id>` as Ben, as Chika and for a random id each gave 404;
  Ben's `ssp_` token with `delete <id> --yes` exited 1 (`not_found` with `--json`). Aiko deleted deck 1 from its page in 2 operations
  (Delete deck, Delete for good; Enter, Esc and Cancel sent no DELETE) and landed on the deck list. After that, deck 1 and a random id
  answered the same everywhere: 404 `not_found` from the API for the deck, its versions, stats, links and visibility as Aiko and Ben;
  "Deck not found" on the deck and version pages; empty lists and searches; 404 for both share links signed out; 404 on the decks origin
  for the old grant URL, an asset and `slides.md`; nothing from MCP `search_decks`, and `read_deck` said no deck with this `deck_id` was
  found. Aiko deleted deck 2 with the CLI and her `ssp_` token: without a terminal and without `--yes` it exited 2; on a terminal it named
  the deck and asked, `n`, an empty answer and `nope` deleted nothing (exit 1), `y` deleted it (204, exit 0); an OAuth access token got 403
  `forbidden`. The Japanese screen showed 資料を削除 and 完全に削除する; one more deck was deleted there. Admin's Usage tab counted
  delete 0 → 3 (screen 2, CLI 1), without deck titles or owner names. Step 7 asks for a rise of exactly two; it was 2 after steps 3 and 5,
  and the third is the deck the walker deleted in step 6 to see deleting work on the Japanese screen. Step 6 asks for that delete
  (手順 3 と同じく迷わず消せること) while step 7 expects a rise of two, so the two steps conflict as written; the playbook is the fixed layer,
  so a person should reword step 7 (for example, "by the number of decks deleted in these steps").

### SC-002: the served CLI is 0.3.0 and has `delete` (`cli-version.out`)

```console
$ curl -sf "$BASE/cli/slidev-spot.tgz" | tar -xzOf - package/package.json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>console.log("CLI_VERSION "+JSON.parse(s).version))'
CLI_VERSION 0.3.0
exit 0 0 0  (BASE=http://127.0.0.1:3000)
$ cd "$(mktemp -d)" && npx -y http://127.0.0.1:3000/cli/slidev-spot.tgz --help
Usage: slidev-spot publish <dir> [options]
       slidev-spot search [<words>...] [--tag <tag>] [options]
       slidev-spot delete <deck> [--yes] [options]
…
delete deletes one of your decks with all its versions, share links and views; it cannot be undone.
…
  -y, --yes          delete: delete without asking
…
exit 0
```

The npx cache entry for that URL (`57aff38927fec148`) held `"version": "0.3.0"`, so the help came from the 0.3.0 CLI.

### SC-003: what `git grep -n '0\.2\.0'` still finds (`grep.out`)

Run before this section was added. Every hit is one of these, none states the current version:

| Where | Hits | Why it stays |
|---|---|---|
| `docs/releases/v0.2.0.md` | 7 | the 0.2.0 release notes |
| `README.md:440`, `README.ja.md:440` | 1 each | the "License and more" links to the 0.2.0 notes |
| `test/e2e/tools/readme-check.ts:36` | 1 | the `docs` list names `docs/releases/v0.2.0.md`, so its links and anchors are checked |
| `docs/releases/v0.3.0.md` | 15 | all in "Upgrading from 0.2.0" and "0.2.0 から上げる" |
| `docs/investigations/upgrade-0.2.0-to-0.3.0.md` and its `run.sh`, `walk.mjs` and `logs/` | 58 + 64 | this record of the upgrade (and, after this section, the section itself) |
| `go.sum:94-95,102-103` | 4 | third-party modules `modernc.org/goabi0 v0.2.0` and `modernc.org/opt v0.2.0` |
| `ui/package-lock.json:3655-3656,4245,4263` | 4 | third-party packages: `open` 10.2.0 (the pattern matches `10.2.0`) and vite-plus's peer range `^0.1.15 \|\| ^0.2.0` |
| `.formica/playbooks/riita10069__slidev-spot/README.md:158` | 1 | the playbook's example of the probe's output format (`CLI_VERSION 0.2.0`); the fixed layer, which builders do not edit |

No miss was found, so nothing was changed.

### SC-006: size and speed (`measure.out`, `e2e-0.3.0.out`, `v0.2.0.out`, `sizes.out`)

There is no docker in the sandbox, so **the image size could not be measured**; `make image-size` printed `22.0MB contents` (the binary
with the UI embedded). For the comparison, v0.2.0 was built again from `1cd33a2` in a fresh worktree (`/tmp/spot-0.2.0`, `make deps` and
`make build`, both exit 0; its served CLI says `"version": "0.2.0"`), and `make e2e E2E_TARGET=binary` ran in each tree. Each number is one
run.

| | 0.2.0 (`1cd33a2`) | 0.3.0 (`bb3fd73`) |
|---|---|---|
| `make image-size` | `22.0MB contents` | `22.0MB contents` |
| `bin/slidev-spot` | 22,007,970 bytes | 22,024,354 bytes (+16,384) |
| served CLI `slidev-spot.tgz` | 21,675 bytes | 25,338 bytes (+3,663) |
| `internal/web/dist` (the UI) | 286,472 bytes | 295,285 bytes (+8,813) |
| e2e `startup_seconds` (launch to the first 200 of `/healthz`) | 0.945 | 0.426 |
| e2e `deck_open_seconds` (navigation to the deck's content in its frame) | 0.254 | 0.253 |
| e2e tests | 83 passed, 0 failed, 88.6 s | 95 passed, 0 failed, 97.8 s |
| rig launch on an empty `DATA_DIR` (`startup_ms` in the ready line) | not run | 361 |

The binary grew by 16,384 bytes (0.07 %). The reason is `delete`: the UI's Delete deck control and its strings (+8,813 bytes of
embedded UI), the CLI's `delete` command in the embedded tarball (+3,663), and the server's `DELETE /api/decks/{id}` and store query
(the rest; that the Go part accounts for the remainder, rounded up to a whole number of 4 KiB, is an inference). The startup and
deck-open times did not grow; the startup difference is within what one sample of each can say.
