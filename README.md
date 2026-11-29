# slidev-spot

Self-hosted, single-container home for Slidev decks — share, search and present Markdown slides inside your team.

A deck is the SPA you built locally with `slidev build` together with the `slides.md` it came from.
slidev-spot stores and shows that pair as it is: it never builds or rewrites a deck.

## Run it

```sh
docker build -t slidev-spot .
docker run -p 3000:3000 -p 3001:3001 -v slidev-spot-data:/data slidev-spot
```

Open http://localhost:3000. `GET /healthz` answers `200 ok` once the server accepts requests.

The image is one process on `gcr.io/distroless/static-debian12:nonroot` (uid 65532): no shell and no Node at runtime.
Everything it keeps (the SQLite database and the deck files) lives in the `/data` volume.

## Configuration

Everything is set with environment variables.

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `3000` | Port of the app origin: the UI and the API. |
| `DECKS_PORT` | `3001` | Port of the decks origin, which serves the deck SPAs. Must differ from `PORT`. |
| `DATA_DIR` | `/data` in the image, `./data` for the bare binary | Directory for the SQLite database and the deck files. |
| `PUBLIC_URL` | `http://localhost:$PORT` | URL of the app origin as browsers reach it. |
| `DECKS_URL` | `http://localhost:$DECKS_PORT` | URL of the decks origin as browsers reach it. |

Behind a reverse proxy, give the two origins two different hostnames and set `PUBLIC_URL` and `DECKS_URL` to them.

## Why decks are on a separate origin

A deck SPA contains JavaScript written by whoever uploaded it.
If it were served from the app origin, that script would run with the app's cookies and could read the app's API responses as the viewer.
Serving decks from a different origin (another port or hostname) puts the browser's same-origin policy between deck code and the app:
deck code cannot read the app's pages, API responses or script-readable state.

Ports alone do not isolate cookies. Browsers scope cookies by host, not by port, so with the default `docker run` above
(one host, two ports) a deck's requests to the app still carry the viewer's cookies; that setup only isolates reads.
For full isolation, serve the decks origin from a different hostname (ideally a different site) and set `DECKS_URL` to it.

## Development

Requires Go (see `go.mod`) and Node.js 24.15+ or 26+, the ranges that jsdom and vitest accept (22.22.2+ also works). The image builds the UI with Node 26 LTS.

| Target | What it does |
|---|---|
| `make deps` | Downloads the Go modules and installs the UI packages (`npm ci`). |
| `make test` | Go unit tests, the UI type check and the UI unit tests. |
| `make build` | Builds the UI into `internal/web/dist` and the binary `bin/slidev-spot` with the UI embedded, with the same flags as the image (`CGO_ENABLED=0 -trimpath -ldflags='-s -w'`). |
| `make run` | Builds, then runs `bin/slidev-spot` with the current environment. |
| `make test-integration` | Builds, then starts the binary on free ports with an empty data directory and checks it over HTTP. |
| `make storybook` | Builds the component catalogue into `ui/storybook-static`. |
| `make image-size` | Prints one line: `<N>MB image` (the image size) when docker can build the Dockerfile, otherwise `<N>MB contents` (the size of `bin/slidev-spot`, about everything the image adds to its base). MB is 10^6 bytes. |

## Dependencies and licenses

slidev-spot is licensed under the Apache License 2.0 (see `LICENSE`).
Every dependency below is under a license that is compatible with it.

### Go modules (compiled into the binary)

| Module | Version | License |
|---|---|---|
| modernc.org/sqlite | v1.63.0 | BSD-3-Clause (the SQLite code it is translated from is public domain) |
| modernc.org/libc | v1.80.1 | BSD-3-Clause (includes MIT-licensed musl code) |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause |
| modernc.org/memory | v1.12.1 | BSD-3-Clause |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause |
| golang.org/x/sys | v0.49.0 | BSD-3-Clause |

`go.mod` also lists github.com/mattn/go-isatty v0.0.24 (MIT) and github.com/ncruces/go-strftime v1.1.0 (MIT);
they are not linked into the Linux binary (`go version -m bin/slidev-spot` shows what is).

### npm packages shipped in the UI bundle

Only the Vue runtime ends up in the embedded UI: vue 3.5.46 and its @vue/runtime-dom, @vue/runtime-core,
@vue/reactivity and @vue/shared packages, all MIT.

### npm packages not shipped (build, test and the Vue compiler)

`ui/package-lock.json` has 340 packages: the five shipped ones above and 335 that are not in the bundle.
Of those 335, 316 are dev-only in the lock. The other 19 are not marked dev because vue depends on them, but the runtime bundle
does not include them: the compiler and server-renderer packages, @babel/parser, postcss and the like, used when the UI is built,
plus typescript, an optional peer of vue. Those 335 by license:

| License | Packages |
|---|---|
| MIT | 295 |
| MPL-2.0 | 12 |
| ISC | 8 |
| Apache-2.0 | 6 |
| BlueOak-1.0.0 | 5 |
| BSD-2-Clause | 4 |
| BSD-3-Clause | 3 |
| 0BSD | 1 |
| MIT OR CC0-1.0 | 1 |

The twelve MPL-2.0 packages are lightningcss (a dependency of vite, which minifies the CSS with it during `vite build`) and its per-platform binaries.
They are not shipped: no part of them is in the binary or the image, and MPL-2.0 is file-level copyleft that does not extend to code that only uses them.
The direct build and test packages are vite, @vitejs/plugin-vue, vitest, @vue/test-utils, jsdom, storybook, @storybook/vue3-vite, vue-tsc (all MIT)
and typescript (Apache-2.0).
