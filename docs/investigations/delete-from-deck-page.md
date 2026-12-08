# Investigation: deleting a deck from its page

This report walks the delete control on the deck page (#80) in a sandbox: the owner deletes a deck with one confirmation and lands on
the deck list, someone who does not own the deck sees no control, and an open frame and a share link of the deleted deck stop working.
It also records the checks and the measurements of that commit, and ends with steps proposed for the playbook.

## Walked in the sandbox

Walked on 2026-12-08 at commit `ec3f585` (ralph: Docs: README.md, README.ja.md and docs/reference.md), in the formica sandbox (Linux x86_64,
Node v24.22.3, npm 11.19.1, Go 1.26.10). The before count was taken on commit `3e4252b` (Implement #78), the base of #80, which has no delete
control on the deck page. `$FORMICA_PLAYBOOK` is the sandbox copy of `.formica/playbooks/riita10069__slidev-spot`, and the other variables
come from the rig (`.formica/rigs/riita10069__slidev-spot.json`): `BASE=http://127.0.0.1:3000`, `PUBLIC_URL=http://127.0.0.1:3000`,
`DECKS_URL=http://127.0.0.1:3001`, `DATA_DIR=/tmp/slidev-spot-data`, `DECKS=/tmp/slidev-spot-decks`, `ADMIN_USERNAME=admin`, and SSO on, with
the rig's test identity provider at `OIDC_ISSUER=http://127.0.0.1:4180`. Share link tokens and frame grants in the output are cut
(`…`); nothing else is changed, except where a line says `…`.

An earlier walk of the same commit, about forty minutes before this one, was lost when the sandbox restarted and wiped the working tree
and `/tmp`; everything below is from the second walk, started at 00:51 UTC after the restart.

### Launching the product

The rig had brought its services up again after the restart, among them the test identity provider
(`node "$FORMICA_PLAYBOOK/twins/oidc.mjs"`). The product was launched with the rig's launch command, which stops the running product,
empties `DATA_DIR`, unpacks the test decks into `DECKS` and runs `make run`:

```console
$ curl -s -o /dev/null -w 'oidc healthz %{http_code}\n' $OIDC_ISSUER/healthz
oidc healthz 200
$ (setsid sh -c "$LAUNCH" > product.log 2>&1 &)    # LAUNCH is the rig's launch.command
$ grep -n "first admin\|ready" product.log
32:time=2026-12-08T00:51:31.586Z level=INFO msg="created the first admin" username=admin
33:time=2026-12-08T00:51:31.586Z level=INFO msg=ready port=3000 decks_port=3001 public_url=http://127.0.0.1:3000 decks_url=http://127.0.0.1:3001 data_dir=/tmp/slidev-spot-data database=sqlite files=volume oidc_issuer=http://127.0.0.1:4180 startup_ms=352
$ curl -s -o /dev/null -w 'healthz %{http_code}\n' $BASE/healthz
healthz 200
```

Then admin published two of the test decks and made both visible to everyone signed in, so that Ben, who signs in with SSO and owns
neither, can open them:

```console
$ node "$FORMICA_PLAYBOOK/e2e/publish.mjs" "$BASE" admin sales-pitch
201 {"id":"4ef1c4dc9074e822","name":"sales-pitch","title":"Lumen Analytics — 導入のご提案","tags":["sales","proposal","営業"],"version":1,"url":"http://127.0.0.1:3000/decks/4ef1c4dc9074e822","updatedAt":"2026-12-08T00:51:32Z","owner":true,"visibility":{"level":"private","groups":[]}}
exit 0
$ node "$FORMICA_PLAYBOOK/e2e/publish.mjs" "$BASE" admin design-review
201 {"id":"adab51e3a04ed789","name":"design-review","title":"Cache invalidation design review","tags":["engineering","design-review","cache"],"version":1,"url":"http://127.0.0.1:3000/decks/adab51e3a04ed789","updatedAt":"2026-12-08T00:51:33Z","owner":true,"visibility":{"level":"private","groups":[]}}
exit 0
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" admin PUT /api/decks/4ef1c4dc9074e822/visibility '{"level":"signed_in","groups":[]}'
AS status=200 user=admin
{"level":"signed_in","groups":[]}
exit 0
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" admin PUT /api/decks/adab51e3a04ed789/visibility '{"level":"signed_in","groups":[]}'
AS status=200 user=admin
{"level":"signed_in","groups":[]}
exit 0
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" u-ben GET /api/decks
AS status=200 user=u-ben
{"decks":[{"id":"adab51e3a04ed789",…,"owner":false},{"id":"4ef1c4dc9074e822",…,"owner":false}]}
exit 0
```

### Walk 1: the owner deletes a deck from its page

In the sandbox browser (Chromium, en-US, light), admin signed in on `/signin` with the password, one browser action at a time. Counting
starts on the signed-in deck list.

| Action | What happened |
|---|---|
| 1. Click the card "Lumen Analytics — 導入のご提案" on the list | The deck page opened, with Share, **Delete deck** and Full screen in the row of buttons next to the title |
| 2. Click **Delete deck** | A dialog opened: "Delete “Lumen Analytics — 導入のご提案”?", "Every version, share link and view count of this deck is removed with it. This can’t be undone.", **Cancel** and **Delete for good** |
| 3. Click **Delete for good** | The three buttons turned disabled, the confirm button reading "Deleting…", and the page went to the deck list by itself. The list had only "Cache invalidation design review" |

![The deck page as the owner, with Delete deck between Share and Full screen](delete-from-deck-page/walk-owner-deck.webp)

![The confirmation dialog, naming the deck](delete-from-deck-page/walk-owner-confirm.webp)

![The deck list after the delete, without the deleted deck](delete-from-deck-page/walk-owner-after-delete.webp)

The product logs every request to the main origin (port 3000); the decks origin (port 3001) logs no request lines: a 404 for a missing or refused grant, deck or file leaves no line, and only
other failures are logged, at ERROR, as `decks origin: …`. Grepped after the
whole walk, the log has one DELETE of a deck from Walk 1, from the click on
**Delete for good**, then admin's sign-out before Walk 2 and Ben's two refused deletes in Walk 2 (below):

```console
$ grep -n 'method=DELETE' product.log
62:time=2026-12-08T00:52:14.401Z level=INFO msg=request method=DELETE path=/api/decks/4ef1c4dc9074e822 status=204 ms=131
68:time=2026-12-08T00:52:37.989Z level=INFO msg=request method=DELETE path=/api/session status=204 ms=487
85:time=2026-12-08T00:53:08.665Z level=INFO msg=request method=DELETE path=/api/decks/adab51e3a04ed789 status=404 ms=0
88:time=2026-12-08T00:53:08.840Z level=INFO msg=request method=DELETE path=/api/decks/0123456789abcdef status=404 ms=0
```

On the list after the delete, the browser tool's `console` action listed no errors. That output was seen during the walk and not saved.

#### The frame and the share link after the delete

Between actions 1 and 2, a share link was made for the deck, and the frame URL the app gives the owner was kept, by a script
(`frame.sh`, kept outside the repository) that runs the commands below and stamps the time at the end of each run. The frame URL
carries a grant that lives one minute (`GrantTTL` in internal/decks/grant.go), so all three runs were within 20 seconds of it.

```console
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" admin POST /api/decks/4ef1c4dc9074e822/links '{}'
AS status=201 user=admin
{"id":1,"version":1,"createdAt":"2026-12-08T00:52:01Z","expiresAt":"2026-12-15T00:52:01Z","url":"http://127.0.0.1:3000/s/2Erd…"}
exit 0
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" admin GET /api/decks/4ef1c4dc9074e822   # keep frameUrl
exit 0
$ curl -s -o /dev/null -w 'frame %{http_code}\n' "$FRAME"   # FRAME=http://127.0.0.1:3001/?spot_grant=…
frame 200
exit 0
$ curl -s -w ' %{http_code}\n' "$BASE/api/shared/$LINK"   # LINK=2Erd…
{"title":"Lumen Analytics — 導入のご提案","tags":["sales","proposal","営業"],"updatedAt":"2026-12-08T00:51:32Z","expiresAt":"2026-12-15T00:52:01Z","frameUrl":"http://127.0.0.1:3001/?spot_grant=…
 200
exit 0
2026-12-08T00:52:01Z
```

The second run (the two curls only) was started together with the click on **Delete for good**, and it still got the deck. Its
share-link request is logged at 00:52:14.194, before the DELETE at 00:52:14.401; the frame request, which the decks origin does not
log, came before it in the script, so it too reached the product before the DELETE (an inference from the order of the curls):

```console
$ curl -s -o /dev/null -w 'frame %{http_code}\n' "$FRAME"   # FRAME=http://127.0.0.1:3001/?spot_grant=…
frame 200
exit 0
$ curl -s -w ' %{http_code}\n' "$BASE/api/shared/$LINK"   # LINK=2Erd…
{"title":"Lumen Analytics — 導入のご提案",…}
 200
exit 0
2026-12-08T00:52:14Z
```

The third run, after the DELETE, with the same frame URL and the same share link:

```console
$ curl -s -o /dev/null -w 'frame %{http_code}\n' "$FRAME"   # FRAME=http://127.0.0.1:3001/?spot_grant=…
frame 404
exit 0
$ curl -s -w ' %{http_code}\n' "$BASE/api/shared/$LINK"   # LINK=2Erd…
{"error":{"code":"not_found","message":"Not found."}}
 404
exit 0
2026-12-08T00:52:19Z
```

Both were found before the delete and not found after it, 18 seconds after the grant was made, so the 404 is not the grant's expiry.
That the frame's 404 is the same as a revoked share link's frame was not compared in this walk; `make e2e` below checks it in Chrome
("an open frame then fails like a revoked share link").

#### The delete is counted once, from the screen

The admin's KPIs, read with a small script (`kpi.mjs`, kept outside the repository) that signs in as admin with
`$FORMICA_PLAYBOOK/e2e/session.mjs` and prints the current week's `counts.delete` of `GET /api/admin/kpis` (`as.mjs` cuts the body at
4000 characters, before the current week):

```console
$ node kpi.mjs "$BASE"
200 2026-W50 delete {"cli":0,"mcp":0,"screen":1}
exit 0
```

### Walk 2: someone who does not own the deck

In the same browser, admin signed out, then **Sign in with SSO** → **Sign in as Ben** on the test identity provider. Ben's list had
"Cache invalidation design review", owned by admin and visible to everyone signed in. Clicking its card opened the deck page with only
**Full screen** in the row of buttons: no **Delete deck** and no **Share**.

![The design-review deck page as Ben, who does not own the deck: no Delete deck](delete-from-deck-page/walk-nonowner-deck.webp)

The API refuses Ben the same way as for a deck that does not exist, and the deck stays:

```console
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" u-ben DELETE /api/decks/adab51e3a04ed789
AS status=404 user=u-ben
{"error":{"code":"not_found","message":"Not found."}}
exit 1
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" u-ben DELETE /api/decks/0123456789abcdef
AS status=404 user=u-ben
{"error":{"code":"not_found","message":"Not found."}}
exit 1
$ node "$FORMICA_PLAYBOOK/e2e/as.mjs" "$BASE" admin GET /api/decks/adab51e3a04ed789 | head -c 120
AS status=200 user=admin
{"id":"adab51e3a04ed789","name":"design-review","title":"Cache invalidation design review","tag
exit 0
```

(`as.mjs` exits 1 when the answer is not 2xx.)

### Before and after: the number of actions

The base commit `3e4252b` was built in a separate worktree, with the same `node_modules` (the package files are the same at both
commits), and run on other ports with its own data directory and without SSO, so that the product on port 3000 kept running:

```console
$ git worktree add --detach .git/formica-80/old-tree 3e4252b
Preparing worktree (detached HEAD 3e4252b)
HEAD is now at 3e4252b Implement #78 (#81)
exit 0
$ make build    # in the worktree
exit 0
$ env -u OIDC_ISSUER -u OIDC_CLIENT_ID -u OIDC_CLIENT_SECRET PORT=3100 DECKS_PORT=3101 PUBLIC_URL=http://127.0.0.1:3100 DECKS_URL=http://127.0.0.1:3101 DATA_DIR=/tmp/old-data ./bin/slidev-spot    # in the worktree
time=2026-12-08T00:53:23.133Z level=INFO msg=ready port=3100 decks_port=3101 public_url=http://127.0.0.1:3100 decks_url=http://127.0.0.1:3101 data_dir=/tmp/old-data database=sqlite files=volume startup_ms=588
$ node "$FORMICA_PLAYBOOK/e2e/publish.mjs" http://127.0.0.1:3100 admin sales-pitch
201 {"id":"888dc8bb0f3934df",…}
exit 0
```

In the browser, admin signed in on `http://127.0.0.1:3100/signin` and clicked the sales-pitch card on the list: the deck page opened
with Share and Full screen, and no way to delete the deck from the screen.

![The deck page as the owner at 3e4252b, before #80: Share and Full screen only](delete-from-deck-page/before-owner-deck.webp)

Counted from the signed-in deck list:

| Task | Before (`3e4252b`) | After (`ec3f585`) |
|---|---|---|
| Open the deck from the list | 1 click (the card) | 1 click (the card) |
| Delete the deck from the screen | not possible: no control on the deck page (the API alone could delete) | 2 more clicks (**Delete deck**, **Delete for good**); the page then goes to the list by itself |

Opening a deck takes as many actions as before: the control sits in the row of buttons that was already there, and adds no step on the
way to the deck. The old product was stopped afterwards (SIGTERM; its log ends with `msg="shutting down"`).

## The checks

All on commit `ec3f585`, in this order, while the product above was running.

`make test`, the rig's unit check (Go, the app, the CLI and the e2e tools):

```console
$ make test
go vet ./...
go vet -tags integration ./...
go test ./...
ok  	github.com/riita10069/slidev-spot/cmd/slidev-spot	0.076s
ok  	github.com/riita10069/slidev-spot/internal/appserver	21.549s
…
ok  	github.com/riita10069/slidev-spot/internal/usage	0.112s
?   	github.com/riita10069/slidev-spot/internal/web	[no test files]
npm --prefix ui run typecheck
…
npm --prefix ui run test
…
 Test Files  33 passed (33)
      Tests  378 passed (378)
…
npm --prefix cli test
…
ℹ tests 89
ℹ pass 89
ℹ fail 0
…
npm --prefix test/e2e run test:unit
…
ℹ tests 99
ℹ pass 99
ℹ fail 0
…
exit 0
```

`make storybook`, the rig's storybook check:

```console
$ make storybook
exit 0
$ tail -4 storybook.full.log    # its output
◇  Output directory: /workspace/ui/storybook-static
│
└  Storybook build completed successfully

```

`make e2e` as the Makefile sets it, `E2E_TARGET=image`, needs docker, and the sandbox has none:

```console
$ make e2e
E2E_TARGET='image' node test/e2e/harness/run.ts
e2e: docker: spawn docker ENOENT
…
- E2E_TARGET=image needs docker, but it is not reachable (docker is not installed): start docker, or run `make e2e E2E_TARGET=binary` to test bin/slidev-spot without it
…
make: *** [Makefile:121: e2e] Error 1
exit 2
```

So it was run with `E2E_TARGET=binary`, which builds bin/slidev-spot and runs it on free ports in Chrome. The nine tests of the delete
suite (test/e2e/suite/delete.test.ts), and the summary (test/e2e/out/summary.md):

```console
$ time make e2e E2E_TARGET=binary
E2E_TARGET='binary' node test/e2e/harness/run.ts
…
✔ the error check still catches the app page's own errors (1085.884087ms)
✔ a member who may see the deck but does not own it has no delete control (487.201308ms)
✔ the owner deletes the deck from its page; an open frame then fails like a revoked share link (2649.899876ms)
✔ the deleted deck's share link shows what an unknown link shows (232.296746ms)
✔ the admin's usage counts the delete once, from the screen (6.197174ms)
✔ screenshots of the delete control and its dialog, en light (SC-004) (800.095383ms)
✔ screenshots of the delete control and its dialog, en dark (SC-004) (751.096037ms)
✔ screenshots of the delete control and its dialog, ja light (SC-004) (763.410526ms)
✔ screenshots of the delete control and its dialog, ja dark (SC-004) (750.806107ms)
…
### End-to-end tests (binary): passed

| Measurement | Value |
|---|---|
| Tests | 92 passed, 0 failed, 0 skipped |
| Startup (launch to first 200 of /healthz) | 0.43 s |
| Deck open (navigation to the deck's content in its frame) | 0.26 s |
| Image size | 22 MB (contents) |
| Duration | 92.1 s |
e2e: wrote test/e2e/out/{measurements.json,summary.md,product.log}

real	1m32.250s
…
exit 0
```

The rig's playbook has three steps. `measure` is quoted under Measurements below. The other two were run by hand later, on port 3000, after
the walk's product had stopped:

```console
$ grep -n "shutting down" product.log
92:time=2026-12-08T00:59:56.051Z level=INFO msg="shutting down"
```

Since the walk's product had stopped, the products that answered these two checks were, by inference, relaunches by the formica
`verify` tool, which relaunches the product with the rig's launch command; those relaunches were not logged, and their times and
startup lines were not kept. `health`, at 01:07 UTC:

```console
$ curl -s -w ' %{http_code}\n' "$BASE/healthz"   # the rig's health step: probe api, /healthz, expect status 200 and contains ok
ok 200
exit 0
```

`home-loads` (the `web` probe opens `/` and expects `slidev-spot` and no console errors), walked by hand in the browser tool at 01:09 UTC, on port 3000
(by inference one of those relaunches, not logged): signed out, `/` went to `/signin`, whose page has the title and text `slidev-spot`, and the tool's `console` action listed no
errors (seen, not saved as a log). The rig's third check, `make test-integration`, was not run by hand for this report.

## Measurements

| Measurement | Value | From |
|---|---|---|
| Startup | 0.43 s (`startup_seconds` 0.429) | test/e2e/out/measurements.json of the `make e2e E2E_TARGET=binary` run |
| Startup, the product's own count | 352 ms (`startup_ms=352`, empty `DATA_DIR`, creates the first admin) | the ready line of the rig-style launch above |
| Deck open | 0.26 s (`deck_open_seconds` 0.256) | test/e2e/out/measurements.json |
| Size | `22.0MB contents` | `make image-size` |

`make image-size` printed `contents`, not `image`: there is no docker in the sandbox, so the size of the image could not be measured. The
value is the size of bin/slidev-spot with the app embedded, which approximates what the image adds to its base.

```console
$ make image-size
22.0MB contents
exit 0
```

The playbook's `e2e/measure.sh`, run against the product that was already up:

```console
$ sh "$FORMICA_PLAYBOOK/e2e/measure.sh" "$BASE"
MEASURE image=22.0MB_contents healthz_ms=9 deck_open_ms=unknown
exit 0
$ sh "$FORMICA_PLAYBOOK/e2e/measure.sh" "$BASE" "$BASE/decks/adab51e3a04ed789"
MEASURE image=22.0MB_contents healthz_ms=4 deck_open_ms=0
exit 0
```

`healthz_ms` counts from just before the script waits for `/healthz`, and the product was already running, so it is not a startup time.
`deck_open_ms` is not a deck-open time either: measure.sh fetches the deck URL with curl, without a session and without following
redirects, and the product logged that request as `GET /decks/adab51e3a04ed789 status=302` (the redirect to sign in), so the value times
that redirect, rounded down to whole milliseconds. The only deck-open figure of this report is the e2e `deck_open_seconds` (0.256 s), the
time until the deck's content shows in its frame. Following the redirect with a session in measure.sh would be a change to the playbook
for a person.

## Screenshots of the control and its dialog

The eight screenshots were taken by `make e2e E2E_TARGET=binary` above (the four "screenshots of the delete control and its dialog"
tests of test/e2e/suite/delete.test.ts) as test/e2e/out/screenshots/delete-&lt;lang&gt;-&lt;theme&gt;-{control,confirm}.png, 1280×720,
signed in as the member who owns the test's sales-pitch deck. They were converted to lossless WebP with ImageMagick's `convert`, the
same way as the walk's screenshots above (from the browser tool, 1280×800):

```console
$ for f in test/e2e/out/screenshots/delete-*.png; do convert $f -define webp:lossless=true docs/investigations/delete-from-deck-page/$(basename $f .png).webp; done
$ ls -l docs/investigations/delete-from-deck-page
total 380
-rw-r--r--. 1 sandbox sandbox 25898 Dec  8 00:53 before-owner-deck.webp
-rw-r--r--. 1 sandbox sandbox 31888 Dec  8 00:56 delete-en-dark-confirm.webp
-rw-r--r--. 1 sandbox sandbox 24036 Dec  8 00:56 delete-en-dark-control.webp
-rw-r--r--. 1 sandbox sandbox 31360 Dec  8 00:56 delete-en-light-confirm.webp
-rw-r--r--. 1 sandbox sandbox 25302 Dec  8 00:56 delete-en-light-control.webp
-rw-r--r--. 1 sandbox sandbox 36436 Dec  8 00:56 delete-ja-dark-confirm.webp
-rw-r--r--. 1 sandbox sandbox 23748 Dec  8 00:56 delete-ja-dark-control.webp
-rw-r--r--. 1 sandbox sandbox 35850 Dec  8 00:56 delete-ja-light-confirm.webp
-rw-r--r--. 1 sandbox sandbox 25298 Dec  8 00:56 delete-ja-light-control.webp
-rw-r--r--. 1 sandbox sandbox 17920 Dec  8 00:53 walk-nonowner-deck.webp
-rw-r--r--. 1 sandbox sandbox 27416 Dec  8 00:53 walk-owner-after-delete.webp
-rw-r--r--. 1 sandbox sandbox 33058 Dec  8 00:53 walk-owner-confirm.webp
-rw-r--r--. 1 sandbox sandbox 28142 Dec  8 00:53 walk-owner-deck.webp
```

Every file is under 37 KB, far below 500 KB.

| | Light | Dark |
|---|---|---|
| English, the control | ![English, light: the deck page with Delete deck](delete-from-deck-page/delete-en-light-control.webp) | ![English, dark: the deck page with Delete deck](delete-from-deck-page/delete-en-dark-control.webp) |
| English, the dialog | ![English, light: the dialog with Cancel and Delete for good](delete-from-deck-page/delete-en-light-confirm.webp) | ![English, dark: the dialog with Cancel and Delete for good](delete-from-deck-page/delete-en-dark-confirm.webp) |
| Japanese, the control | ![Japanese, light: the deck page with 資料を削除](delete-from-deck-page/delete-ja-light-control.webp) | ![Japanese, dark: the deck page with 資料を削除](delete-from-deck-page/delete-ja-dark-control.webp) |
| Japanese, the dialog | ![Japanese, light: the dialog with やめる and 完全に削除する](delete-from-deck-page/delete-ja-light-confirm.webp) | ![Japanese, dark: the dialog with やめる and 完全に削除する](delete-from-deck-page/delete-ja-dark-confirm.webp) |

## Proposed playbook steps

For a person to add to the playbook (`.formica/playbooks/riita10069__slidev-spot`); this run did not edit `.formica`. The first block is
a new charter file, `manual/delete.md`, walked with the `web` probe (the sandbox browser) and the `publish`, `as`, `decks` and `api`
probes. The playbook's existing `web` step (`home-loads` in the rig file) takes only a path and an expectation, so the owner's delete →
list is written as charter steps, not as one `web` step. The second block is a sentence for step 3 of `manual/admin-usage.md`. The third
is a possible entry for the rig's `explore` list; its `when` matches the files of this commit (the delete route in
internal/appserver/api.go and the control's string key in DeckDeleteControl.vue).

````markdown
# 資料の持ち主が資料の画面から資料を消し、ほかの人には消す操作が見えない

1. `publish admin sales-pitch` と `publish admin design-review` で二つ置き、`as admin PUT /api/decks/<id>/visibility '{"level":"signed_in","groups":[]}'` で、どちらも名乗った人みんなに見せる。
2. web の probe で、admin として名乗り、資料の一覧から sales-pitch を開く。一覧から資料の画面まで一回の操作で着き、題の横の操作の並びに「Delete deck」があることをスクショで見る。一覧から資料を開くまでの操作の数が増えていたら落ちとする。
3. 消す前に、`as admin POST /api/decks/<id>/links '{}'` で共有リンクを一つ作り、`as admin GET /api/decks/<id>` の答えの frameUrl を控える。frameUrl の grant は一分で切れるので、4 と 5 を一分の内に行う。`decks /?spot_grant=<grant>` が 200 で、`api /api/shared/<共有リンクの token>` が 200 であることを見る。
4. 「Delete deck」を押す。確かめの dialog が資料の題を出し、版と共有リンクと閲覧の数もいっしょに消え、元に戻せないと書くことを見る。「Delete for good」を一度押し、画面がひとりでに資料の一覧に移り、一覧にその資料が無いことをスクショで見る。押す数が、「Delete deck」と「Delete for good」の二回を超えたら落ちとする。console に誤りが出たら落ちとする。
5. 一覧に移ってから、`decks /?spot_grant=<3 の grant>` が 404 になり、`api /api/shared/<3 の token>` が 404 と `not_found` になることを見る。`as admin GET /api/decks/<id>` も 404 になることを見る。どれかが資料を返したら落ちとする。
6. 名乗りを外し、SSO の「Sign in as Ben」で Ben として名乗る。一覧から design-review を開き、資料の画面に「Delete deck」も「Share」も無く、「Full screen」だけがあることをスクショで見る。消す操作が見えたら落ちとする。
7. `as u-ben DELETE /api/decks/<design-review の id>` が 404 と `not_found` で断られ、`as u-ben DELETE /api/decks/0123456789abcdef` と同じ答えであることを見る。`as admin GET /api/decks/<design-review の id>` が 200 のままであることを見る。
8. 日本語 (locale ja-JP) と暗い画面 (colorScheme dark) でも 2 と 4 を歩き、「資料を削除」「やめる」「完全に削除する」が切れずに並ぶことをスクショで見る。dialog は「やめる」で閉じ、資料が残ることを見る。
````

````markdown
3. の終わりに足す: 置いた資料を一つ、持ち主の画面で「Delete deck」と「Delete for good」で消し、今の週の内訳の Delete が画面に 1、CLI に 0、MCP に 0 になることを見る。`as admin GET /api/admin/kpis` の今の週の `counts.delete` も `{"cli":0,"mcp":0,"screen":1}` であることを見る。一度消して 2 以上に数えられたら落ちとする。
````

```json
{
  "name": "delete",
  "goal": "The owner deletes a deck from its page with one confirmation and lands on the deck list; nobody else sees the control; the deleted deck's frame and share link answer 404.",
  "start": "/",
  "file": "manual/delete.md",
  "screenshots": 4,
  "when": "git grep -qE 'DELETE /api/decks/\\{id\\}' -- 'internal/*.go' ':!*_test.go' && git grep -q 'deck.delete.open' -- 'ui/src/*.vue'",
  "touches": ["ui/**", "internal/**", "cmd/**"]
}
```
