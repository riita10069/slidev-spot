# Contributing to slidev-spot

[English](#english) · [日本語](#日本語)

## English

Every pull request and every push to `main` runs `.github/workflows/ci.yml`. It has four jobs, and you can run each one on your machine first with a single make target.
The tools you need are in the [Development](docs/reference.md#development) section of `docs/reference.md`: Go (the version in `go.mod`) and Node.js 24.15+ or 26+; run `make deps` once.

### What CI checks

| Job | Runs | What it checks |
|---|---|---|
| `unit` | `make test-timed` | `make test`: `go vet` (also with `-tags integration`), the Go unit tests, the type checks of the UI, the CLI and `test/e2e`, and the UI, CLI and `test/e2e` unit tests (these check the README's configuration table against the variables the code reads, with `test/e2e/tools/env-table.ts`, and that the documents' images and links resolve, with `test/e2e/tools/readme-check.ts`). It then prints a table of the 10 slowest tests and `make test took Ns (budget Bs)`, also in the job summary. The job fails when a test fails or when `make test` takes longer than the budget, `UNIT_BUDGET_SECONDS` (120 s). |
| `integration` | `make test-integration` | Builds `bin/slidev-spot`, starts it on free ports with an empty data directory and checks it over HTTP. The job also starts PostgreSQL and an S3-compatible server (`rclone serve s3`) and passes them in `TEST_DATABASE_URL` and `TEST_S3_*`. The same checks run on all four combinations of store and deck files (`INTEGRATION_DB=sqlite` or `postgres`, `INTEGRATION_FILES=volume` or `s3`): on PostgreSQL each start gets a fresh database, on S3 a fresh bucket. It also runs the PostgreSQL store's and the S3 deck files' own tests. Each run is labelled and timed, about 12 s per combination. |
| `e2e` | `make e2e` | Builds the Docker image and starts it as in the README's [Quick start](README.md#quick-start), with a test OpenID Connect provider for single sign-on, and drives it in Chrome, over HTTP and with the CLI it serves. It runs the feature tests (one file per shipped feature in `test/e2e/suite/`), the permission matrix (`permissions.test.ts`: another user's deck, tried every way in, never shows) and the isolation checks (`isolation.test.ts`: a deck's JavaScript cannot reach the app's API or session cookie). The artifact `measurements` (`measurements.json`: image size, startup seconds, seconds until a deck opens, the test counts) is uploaded on every run. When the job fails, `e2e-failure` has the logs (`out/*.log`) and a screenshot of each failed browser test (`out/screenshots/`). |
| `release-image` | `make image-check` | Builds the Docker image (on CI with buildx, reading the e2e job's cache, then `sh test/e2e/tools/release-image-check.sh slidev-spot:local`, the script `make image-check` runs) and boots it with the README's [Quick start](README.md#quick-start) environment, its ports published on `127.0.0.1` only and an admin password generated for the run (never printed; masked on GitHub Actions). Then it runs the smoke check (`make smoke`, `test/e2e/tools/smoke.ts`): the UI, the admin's sign-in, a token that lists decks and publishes a test deck, and that deck on the decks origin. It always removes the container and its volume, and prints the container's log first when the check failed. It runs on every push to `main` and on the pull requests that touch what goes into the image (the `Dockerfile`, `.dockerignore`, `go.mod`, `go.sum`, `cmd/`, `internal/`, `ui/`, `cli/`), what the check runs or publishes (`test/e2e/tools/smoke.ts`, `test/e2e/tools/release-image-check.sh`, `test/e2e/fixtures/onboarding/`) or what drives it (the `Makefile`, `ci.yml`, `release.yml`); any other pull request gets one `Release-image check: skipped` line in its job summary. |

### Run them locally

```sh
make deps                       # once, and after a lockfile changes
make test                       # the unit job without the timing
make test-timed                 # the unit job as CI runs it (slowest 10, 120 s budget)
make test-integration           # the integration job
make e2e                        # the e2e job with the Docker image
make e2e E2E_TARGET=binary      # the e2e job with bin/slidev-spot, without docker
make smoke                      # the smoke check against a running product (needs ADMIN_PASSWORD)
make image-check                # the release-image job (needs docker)
make readme-assets              # the README's screenshots and demos in docs/assets
```

`make e2e` needs a Chrome or Chromium. It uses `CHROME_PATH` when set (for example `CHROME_PATH=/usr/bin/chromium make e2e E2E_TARGET=binary`), else one in the usual places.
Without one, install one for playwright-core: `cd test/e2e && npx playwright-core install chromium`.
With the image, docker must be running (without it `make e2e` stops at once and names `E2E_TARGET=binary`), and ports 3000 and 3001 must be free. With Docker Desktop, use `E2E_TARGET=binary` (the test provider is reached through the docker bridge, which Docker Desktop keeps in its VM).
The results are in `test/e2e/out/` (`summary.md`, `measurements.json`, `product.log`, `screenshots/`).
`make readme-assets` captures the README's screenshots from a fresh product with sample data only, with `bin/slidev-spot` unless `E2E_TARGET=image`, and needs the same Chrome. It also records the animated demos (`demo-en.webp`, `demo-ja.webp`: the served CLI publishing a deck, then the app opening it), each on another fresh product, on ports 3000 and 3001 when both are free (so they show `http://localhost:3000`), else on free ports. Run it when a screen or the CLI's output changes and commit the files in `docs/assets/`; it fails when a frame would show a secret, a still is over 500 KB, or a demo is over 5 MB or 15 s.
`make test-integration` needs no services: it checks the default SQLite and volume (`INTEGRATION_DB=sqlite INTEGRATION_FILES=volume`). With `TEST_DATABASE_URL` (PostgreSQL 15 or later built with ICU, as CI's 17.6 is, whose user may create databases, with `pg_trgm` available) it runs the same checks with the binary on PostgreSQL (`INTEGRATION_DB=postgres`), each start in a fresh database `spot_it_<random>`, and the PostgreSQL store's tests in `internal/store/postgres`, each in a fresh database `spot_test_<random>`; every database is dropped at its end. With `TEST_S3_ENDPOINT`, `TEST_S3_ACCESS_KEY_ID` and `TEST_S3_SECRET_ACCESS_KEY` it runs them with the deck files on that S3-compatible server (`INTEGRATION_FILES=s3`), each start in a fresh bucket, and the S3 deck files' tests; with both, also on PostgreSQL and S3 together. Leave a variable out to skip its combinations. To run one combination, build once and pick it with `INTEGRATION_DB` and `INTEGRATION_FILES`, with the same `TEST_*` variables: `make build && INTEGRATION_DB=postgres INTEGRATION_FILES=s3 go test -count=1 -tags integration ./test/integration/...`.

### The rules

- A new feature lands with its unit tests and its end-to-end regression tests: a file in `test/e2e/suite/` for a new feature, a test in the feature's file for a change, and a row in the [End-to-end tests](docs/reference.md#end-to-end-tests) table of `docs/reference.md` for a new file.
- A new way in (a screen, an API route, an MCP tool, a CLI command, a path on the decks origin) adds rows to the permission matrix in `test/e2e/suite/permissions.test.ts`. The rows are data (way in, caller, check), so this is a new row, not a new test.
- Unit tests use no network, no docker, no sleeps and no waits on the real clock. Use fakes, `httptest`, temporary directories and fake timers. Anything that needs a running product belongs in `test/integration` or `test/e2e`. A test that needs time to pass uses a clock it controls: the decks service and the OIDC provider take a `now` function, and the UI tests use `vi.useFakeTimers()`.
- Never skip, loosen or retry a test to make CI green. When a test fails, fix the code or the test's real mistake. A slow test is fixed, not moved out of the budget. The e2e harness never retries, and end-to-end tests wait by polling with a deadline, never by sleeping.

### Releases

`.github/workflows/release.yml` publishes a release from a `v*` tag on `main`; pushing that tag is the gate, and nothing else waits for an approval. Its `build` job builds the `linux/amd64` image without pushing it and runs the CLI's build and tests; it also runs on every pull request that touches the workflow, the `Dockerfile`, `cli/` or the release-image check's files, as a dry run. On a tag it first checks that the tag is `v` + the `version` in `cli/package.json` and that the tagged commit is on `main`. Then `publish-image` pushes `ghcr.io/riita10069/slidev-spot:<version>` and `:latest`, and after it `github-release`, which has only `contents: write`, runs `gh release create --verify-tag --generate-notes` with `GITHUB_TOKEN` and puts the `docker run` line for that image at the top of the release. The CLI is not published to npm: each server serves its own at `/cli/slidev-spot.tgz`. The notes of each release are in `docs/releases/`.

Before anything is pushed, the image is booted and checked with the same check as CI's `release-image` job (`test/e2e/tools/release-image-check.sh`, which runs the smoke check): the `build` job checks the image it built, also in the dry run, and `publish-image` builds the image loaded, checks it and only then pushes it. A failed check fails its job, so nothing reaches ghcr.io and no GitHub release is made. After the push, `publish-image` compares the checked image's config digest with the config digest of the image it pushed for the runner's platform (`linux/amd64`, the only platform it builds), and fails when they differ, so no GitHub release is made for an image that was not checked. To run the same smoke check yourself against `make run` started with the README's environment, run `ADMIN_PASSWORD=<that password> make smoke` (set `SMOKE_APP_URL` and `SMOKE_DECKS_URL` when it listens on other ports); against a Docker image, run `make image-check`.

### Dependency updates

`.github/dependabot.yml` has GitHub check five sources once a week and open update pull requests on its own: the Go modules (`go.mod` at the root), the UI's npm packages (`ui/`), the CLI's npm packages (`cli/`), the `Dockerfile`'s base images and the GitHub Actions in `.github/workflows/`.
For Go and npm, the minor and patch bumps come as one grouped pull request per directory and each major bump as its own; the base images and the Actions get one pull request per bump. At most five are open at a time for each source.
They run the same CI as any pull request, and nothing merges on its own: a person reviews and merges each one.

## 日本語

pull request と `main` への push のたびに `.github/workflows/ci.yml` が動きます。ジョブは四つで、どれも手元で一つの make ターゲットで先に動かせます。
要る道具は `docs/reference.md` の [Development](docs/reference.md#development) にあります。Go（`go.mod` の版）と Node.js 24.15 以上か 26 以上です。最初に一度 `make deps` を動かします。

### CI が確かめること

| ジョブ | 動かすもの | 確かめること |
|---|---|---|
| `unit` | `make test-timed` | `make test`：`go vet`（`-tags integration` 付きでも）、Go の単体テスト、UI・CLI・`test/e2e` の型検査、UI・CLI・`test/e2e` の単体テスト（README の設定の表が、コードの読む環境変数と合っているかを `test/e2e/tools/env-table.ts` で、文書の画像とリンクが辿れるかを `test/e2e/tools/readme-check.ts` で確かめます）。続けて遅いテスト 10 件の表と `make test took Ns (budget Bs)` を出し、ジョブの summary にも書きます。テストが落ちたとき、または `make test` が予算 `UNIT_BUDGET_SECONDS`（120 秒）を超えたときにジョブが落ちます。 |
| `integration` | `make test-integration` | `bin/slidev-spot` を build し、空のデータディレクトリで空いているポートに起動して、HTTP で確かめます。ジョブは PostgreSQL と S3 互換のサーバー（`rclone serve s3`）も起動し、`TEST_DATABASE_URL` と `TEST_S3_*` で渡します。同じ確かめを、store と資料のファイルの置き場の四つの組み合わせ（`INTEGRATION_DB=sqlite` か `postgres`、`INTEGRATION_FILES=volume` か `s3`）すべてで走らせます。PostgreSQL では起動ごとに新しいデータベースを、S3 では起動ごとに新しい bucket を作ります。PostgreSQL の store と S3 の資料のファイルの試験も走らせます。どの回にも名前と秒数が付き、一つの組み合わせはおよそ 12 秒です。 |
| `e2e` | `make e2e` | Docker image を build し、README の [Quick start](README.md#quick-start) のとおりに、シングルサインオン用のテスト OpenID Connect プロバイダと一緒に起動し、Chrome と HTTP と、製品が配る CLI から動かします。機能のテスト（出した機能ごとに `test/e2e/suite/` に一つのファイル）、権限の表（`permissions.test.ts`：ほかの人の資料を、あらゆる入り口から試しても見えないこと）、隔離の確認（`isolation.test.ts`：資料の JavaScript が本体の API にもセッション cookie にも届かないこと）を動かします。artifact `measurements`（`measurements.json`：image の大きさ、起動までの秒数、資料を開くまでの秒数、テストの数）は毎回上げます。ジョブが落ちたときは `e2e-failure` にログ（`out/*.log`）と、落ちたブラウザのテストごとのスクリーンショット（`out/screenshots/`）が入ります。 |
| `release-image` | `make image-check` | Docker image を build し（CI では e2e ジョブの cache を読む buildx で build してから、`make image-check` が動かすのと同じ script `sh test/e2e/tools/release-image-check.sh slidev-spot:local` を動かします）、README の [Quick start](README.md#quick-start) の環境で起動します。ポートは `127.0.0.1` にだけ出し、管理者のパスワードはその回のために作ります（表示しません。GitHub Actions では隠します）。続けてスモークチェック（`make smoke`、`test/e2e/tools/smoke.ts`）を動かします。UI、管理者のサインイン、資料の一覧と試験用の資料の公開ができる token、資料の origin でのその資料を確かめます。コンテナとその volume は必ず消し、チェックが落ちたときは先にコンテナのログを出します。`main` への push のたびと、image に入るもの（`Dockerfile`、`.dockerignore`、`go.mod`、`go.sum`、`cmd/`、`internal/`、`ui/`、`cli/`）、チェックが動かすものと公開するもの（`test/e2e/tools/smoke.ts`、`test/e2e/tools/release-image-check.sh`、`test/e2e/fixtures/onboarding/`）、チェックを動かすもの（`Makefile`、`ci.yml`、`release.yml`）に触れる pull request で動きます。ほかの pull request では、ジョブの summary に `Release-image check: skipped` の一行だけを書きます。 |

### 手元で動かす

```sh
make deps                       # 最初に一度と、lockfile が変わったとき
make test                       # unit ジョブ（時間の計測なし）
make test-timed                 # CI と同じ unit ジョブ（遅いテスト 10 件、予算 120 秒）
make test-integration           # integration ジョブ
make e2e                        # Docker image で e2e ジョブ
make e2e E2E_TARGET=binary      # docker なしで bin/slidev-spot を使う e2e ジョブ
make smoke                      # 動いている製品へのスモークチェック（ADMIN_PASSWORD が要る）
make image-check                # release-image ジョブ（docker が要る）
make readme-assets              # docs/assets の README のスクリーンショットとデモ
```

`make e2e` には Chrome か Chromium が要ります。`CHROME_PATH` があればそれを（たとえば `CHROME_PATH=/usr/bin/chromium make e2e E2E_TARGET=binary`）、なければよくある場所のものを使います。
どれも無いときは playwright-core 用に入れます：`cd test/e2e && npx playwright-core install chromium`。
image で動かすときは docker が動いていて（無ければ `make e2e` はすぐに止まり、`E2E_TARGET=binary` を案内します）、ポート 3000 と 3001 が空いている必要があります。Docker Desktop では `E2E_TARGET=binary` を使います（テストのプロバイダには docker bridge を通して届きますが、Docker Desktop ではそれが VM の中にあるためです）。
結果は `test/e2e/out/`（`summary.md`、`measurements.json`、`product.log`、`screenshots/`）にあります。
`make readme-assets` は、サンプルのデータだけを入れた新しい製品から README のスクリーンショットを撮ります。`E2E_TARGET=image` でなければ `bin/slidev-spot` を使い、同じ Chrome が要ります。動くデモ (`demo-en.webp`、`demo-ja.webp`: 配られた CLI で資料を置き、アプリで開くところ) も、それぞれ別の新しい製品で、port 3000 と 3001 が両方空いていればそこで (`http://localhost:3000` と写ります)、そうでなければ空いている port で録ります。画面か CLI の出力が変わったら実行し、`docs/assets/` のファイルを commit します。秘密が写るとき、静止画が 500 KB を超えるとき、またはデモが 5 MB か 15 秒を超えるときは失敗します。
`make test-integration` にサービスは要りません。既定の SQLite と volume（`INTEGRATION_DB=sqlite INTEGRATION_FILES=volume`）で確かめます。`TEST_DATABASE_URL`（ICU 付きで build された PostgreSQL 15 以降で（CI は 17.6）、データベースを作れる利用者のもの。`pg_trgm` を使えること）があれば、binary を PostgreSQL で起動して同じ確かめを走らせ（`INTEGRATION_DB=postgres`、起動ごとに新しいデータベース `spot_it_<random>`）、`internal/store/postgres` の PostgreSQL の store の試験も、試験ごとに作る新しいデータベース `spot_test_<random>` で走らせます。どのデータベースも終わりに消します。`TEST_S3_ENDPOINT`、`TEST_S3_ACCESS_KEY_ID`、`TEST_S3_SECRET_ACCESS_KEY` があれば、資料のファイルをその S3 互換のサーバーに置いて（`INTEGRATION_FILES=s3`、起動ごとに新しい bucket）同じ確かめと S3 の資料のファイルの試験を走らせます。両方あれば、PostgreSQL と S3 を一緒に使う組み合わせでも走らせます。変数を外せば、その組み合わせは走りません。一つの組み合わせだけを走らせるときは、一度 build してから、同じ `TEST_*` の変数のもとで `INTEGRATION_DB` と `INTEGRATION_FILES` で選びます：`make build && INTEGRATION_DB=postgres INTEGRATION_FILES=s3 go test -count=1 -tags integration ./test/integration/...`。

### 決まり

- 新しい機能は、単体テストと end-to-end の回帰テストと一緒に入れます。新しい機能なら `test/e2e/suite/` にファイルを足し、変更ならその機能のファイルにテストを足し、新しいファイルは `docs/reference.md` の [End-to-end tests](docs/reference.md#end-to-end-tests) の表に一行足します。
- 新しい入り口（画面、API の経路、MCP のツール、CLI のコマンド、資料の origin のパス）を足したら、`test/e2e/suite/permissions.test.ts` の権限の表に行を足します。行はデータ（入り口、呼ぶ人、確かめ方）なので、足すのはテストではなく行です。
- 単体テストは、ネットワーク、docker、sleep、実時間の待ちを使いません。fake、`httptest`、一時ディレクトリ、fake timer を使います。動いている製品が要るものは `test/integration` か `test/e2e` に置きます。時間が進む必要のあるテストは、自分で動かせる時計を使います。資料のサービスと OIDC のプロバイダは `now` の関数を受け取り、UI のテストは `vi.useFakeTimers()` を使います。
- CI を緑にするために、テストを飛ばしたり、緩めたり、やり直したりしません。テストが落ちたら、コードか、テストの本当の誤りを直します。遅いテストは予算の外に出さずに速くします。e2e の harness はやり直さず、end-to-end のテストは sleep ではなく期限つきの polling で待ちます。

### リリース

`.github/workflows/release.yml` は、`main` に push した `v*` の tag から版を出します。tag を push することが関門で、ほかに承認を待つところはありません。`build` ジョブは `linux/amd64` の image を push せずに build し、CLI の build とテストを動かします。workflow、`Dockerfile`、`cli/`、release-image チェックのファイルに触れる pull request でも、dry run としてこのジョブだけが動きます。tag では、先に tag が `v` + `cli/package.json` の `version` であることと、tag の commit が `main` にあることを確かめます。そのあと `publish-image` が `ghcr.io/riita10069/slidev-spot:<version>` と `:latest` を push し、それが通ったら `contents: write` だけを持つ `github-release` が `GITHUB_TOKEN` で `gh release create --verify-tag --generate-notes` を動かし、release の冒頭にその image の `docker run` の一行を入れます。CLI は npm には出しません。どのサーバーも自分の CLI を `/cli/slidev-spot.tgz` で配ります。版ごとのリリースノートは `docs/releases/` にあります。

何かを push する前に、CI の `release-image` ジョブと同じチェック（スモークチェックを動かす `test/e2e/tools/release-image-check.sh`）で image を起動して確かめます。`build` ジョブは build した image を dry run でも確かめ、`publish-image` は image を push せずに読み込んで確かめてから push します。チェックが落ちるとそのジョブが落ちるので、ghcr.io には何も届かず、GitHub の release も作られません。push のあと、`publish-image` は確かめた image の config の digest と、push した image のうち runner の platform（build するただ一つの platform の `linux/amd64`）の config の digest を比べ、違えば落ちるので、確かめていない image の GitHub の release は作られません。同じスモークチェックを手元で動かすには、README の環境で起動した `make run` に対して `ADMIN_PASSWORD=<そのパスワード> make smoke` を動かします（ほかのポートで動いているときは `SMOKE_APP_URL` と `SMOKE_DECKS_URL` を渡します）。Docker image に対しては `make image-check` を動かします。

### 依存の更新

`.github/dependabot.yml` で、GitHub が週に一度、五つの置き場を確かめて、更新の pull request を自分で開きます。Go の module（ルートの `go.mod`）、UI の npm package（`ui/`）、CLI の npm package（`cli/`）、`Dockerfile` の base image、`.github/workflows/` の GitHub Actions です。
Go と npm では、minor と patch の更新はディレクトリごとに一つの pull request にまとめ、major の更新は一つずつ別の pull request にします。base image と Actions は更新ごとに一つの pull request です。開いたままにするのは、置き場ごとに五つまでです。
どれもほかの pull request と同じ CI を通り、ひとりでに merge されるものはありません。一つずつ人が見て merge します。
