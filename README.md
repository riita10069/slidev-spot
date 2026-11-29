# slidev-spot

Self-hosted, single-container home for Slidev decks — share, search and present Markdown slides inside your team.

A deck is the SPA you built locally with `slidev build` together with the `slides.md` it came from.
slidev-spot stores and shows that pair as it is: it never builds or rewrites a deck.

## Run it

```sh
docker build -t slidev-spot .
docker run -p 3000:3000 -p 3001:3001 -v slidev-spot-data:/data \
  -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD='choose-a-password' slidev-spot
```

On its first start, with no admin in the database, slidev-spot creates the admin named by `ADMIN_USERNAME` and `ADMIN_PASSWORD`.
Without them it logs which variable is missing and exits. Once an admin exists they are ignored, so changing them never overwrites an account.

Open http://localhost:3000 and sign in as that admin. `GET /healthz` answers `200 ok` once the server accepts requests.

The image is one process on `gcr.io/distroless/static-debian12:nonroot` (uid 65532): no shell and no Node at runtime.
Everything it keeps (the SQLite database and the deck files) lives in the `/data` volume.

## Signing in

Every page except the sign-in screen needs a session. Signed out, any page (`/`, `/admin`, a path that does not exist) redirects to `/signin`,
and every `/api` path answers the same `401` (see [API](#api)). For an app page other than home, the redirect keeps the page's path (`/signin?next=%2Fadmin`;
the server's redirect drops the query, while a page the app was already showing keeps it), and signing in opens that page, so a link someone sent you still works after you sign in. A `next` that is not a path on the app opens the home page.

- Sign in with a username and password. Usernames are case-insensitive (`Ben` signs in as `ben`).
  A wrong password and an unknown username get the same message, so the screen does not tell which usernames exist.
- After 5 consecutive failed sign-ins for one username, its sign-in is refused for 30 seconds, and each further failure doubles that, up to 15 minutes.
  The counts are kept in memory per username and are forgotten once 15 minutes have passed since both the last failure and the end of its lock
  (so a username at the full 15-minute lock is forgotten 30 minutes after its last failure), or on a restart.
- A session lasts 14 days. **Sign out** in the header ends it on the server, so the old cookie no longer works anywhere.
- An admin has an **Admin** link in the header. There they create users (with the role `user` or `admin` and an initial password),
  remove users (which ends their sessions at once; the last admin cannot be removed), create and remove groups, and add and remove members.
  A user who is not an admin never sees that screen: `/admin` sends them home and the admin API answers `403`.

The first admin comes from `ADMIN_USERNAME` and `ADMIN_PASSWORD` on the first start; everyone else is created on the admin screen or with the admin API.

## Configuration

Everything is set with environment variables.

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `3000` | Port of the app origin: the UI and the API. |
| `DECKS_PORT` | `3001` | Port of the decks origin, which serves the deck SPAs. Must differ from `PORT`. |
| `DATA_DIR` | `/data` in the image, `./data` for the bare binary | Directory for the SQLite database and the deck files. |
| `PUBLIC_URL` | `http://localhost:$PORT` | URL of the app origin as browsers reach it (an absolute `http` or `https` URL). |
| `DECKS_URL` | `http://localhost:$DECKS_PORT` | URL of the decks origin as browsers reach it. Must be a different origin from `PUBLIC_URL`. |
| `ADMIN_USERNAME` | none; required on the first start | Username of the first admin: 1 to 64 of `a-z`, `0-9`, `.`, `_`, `-` (uppercase letters are lowercased). Used only while there is no admin. |
| `ADMIN_PASSWORD` | none; required on the first start | Initial password of the first admin, 8 to 72 bytes. Used only while there is no admin, and never logged. |

Behind a reverse proxy, give the two origins two different hostnames (the decks one ideally on another site) and set `PUBLIC_URL` and `DECKS_URL` to them.
The proxy must pass the browser's `Host` header through unchanged (for nginx, `proxy_set_header Host $host;`): the app compares it with `Origin` to tell its own pages from others.

## Why decks are on a separate origin

A deck SPA contains JavaScript written by whoever uploaded it, so it never runs on the app origin.
The decks origin (`DECKS_URL`) is a different origin from the app (`PUBLIC_URL`), and the server refuses to start when the two name the same origin.
The browser's same-origin policy then keeps deck code from reading the app's pages and API responses.

Cookies are scoped by host, not by port, so on one host with two ports (the `docker run` above) a browser still attaches the app's cookies
to requests a deck makes to the app. The app therefore refuses those requests itself:

- A request whose `Sec-Fetch-Site` is not `same-origin` or `none` gets `403`. The only exception is a `GET` or `HEAD` top-level navigation
  (a link from elsewhere); a `POST` or other unsafe method from another site is refused even as a navigation.
  Fetches, scripts, images, posted forms and frames from a deck or any other site are refused by the app, so they can neither act as the viewer
  nor tell what exists.
- A request from a browser that sends no `Sec-Fetch-Site` gets `403` when its `Origin` is not the app's host, whatever the method.
  Such browsers send no `Origin` on plain subresource loads (an image or a classic script), so those are not caught by this rule.
- Requests with neither header (the CLI, curl, health probes) are not page requests and pass this check
  (on the API, a state-changing request with a body must still be JSON; see below).

The session cookie `slidev_spot_session` is host-only (no `Domain`), `HttpOnly`, `SameSite=Lax`, and `Secure` when `PUBLIC_URL` is `https`,
so a deck's script cannot read it through `document.cookie`, and the decks origin never reads or accepts it.
With an `https` `PUBLIC_URL` it is named `__Host-slidev_spot_session`, so browsers refuse a same-named cookie that a script elsewhere on the site sets with a `Domain` or on another `Path`.
A request that carries more than one session cookie (a script on the same host can plant one on a narrower `Path`) is treated as signed out.
Because `SameSite` does not separate two ports of one host, every state-changing API request (`POST`, `PUT`, `DELETE`, ...) from a browser must also carry an
`Origin` (or, without one, a `Referer`) on `PUBLIC_URL`'s origin, and a request with a body must be `Content-Type: application/json`; anything else gets `403`.
A request with none of `Origin`, `Referer` and `Sec-Fetch-Site` is not a page in a browser (curl, a script, the CLI; every current browser sends `Origin`
on these methods), as for the rule above, so only its body is checked: it must still be JSON, which an HTML form cannot send.
So open the app at exactly `PUBLIC_URL` (with the default, `http://localhost:3000`, not `http://127.0.0.1:3000`), or sign-in is refused.

## API

The JSON API is on the app origin under `/api`. Every path except `POST /api/session` needs a session; signed out, every `/api` path,
known or not, answers the same `401 {"error":"unauthenticated"}`. The one exception comes first: a state-changing request
(`POST`, `PUT`, `DELETE`, ...) whose `Origin` or `Referer` is not on `PUBLIC_URL`'s origin, from a browser without either, or with a body that is not
`Content-Type: application/json` gets `403 forbidden`, signed in or not (see [above](#why-decks-are-on-a-separate-origin)).
A client that is not a browser (curl, a script) sends neither header and is not refused for its origin, but a request with a body must still be JSON
(with curl, `-H 'Content-Type: application/json'` next to `-d`). Errors are `{"error":"<code>"}`. The API sends no CORS headers.

| Request | Answer |
|---|---|
| `POST /api/session` `{"username","password"}` | `204` and the session cookie (14 days). `401 invalid_credentials` for a wrong password and an unknown user alike, `429 too_many_attempts` while the username is throttled, `403 forbidden` from a page on another origin. |
| `DELETE /api/session` | Ends the session, expires the cookie, `204`. |
| `GET /api/me` | `{"id","username","role"}`. |
| `GET /api/admin/users` | `{"users":[{"id","username","role"}]}` |
| `POST /api/admin/users` `{"username","password","role"}` | `201` and the user. `role` is `user` (the default) or `admin`. |
| `DELETE /api/admin/users/{id}` | `204`; the user's sessions end. `409 last_admin` for the only admin. |
| `GET /api/admin/groups` | `{"groups":[{"id","name","members":[user]}]}` |
| `POST /api/admin/groups` `{"name"}` | `201` and the group. |
| `DELETE /api/admin/groups/{id}` | `204`. |
| `PUT` / `DELETE /api/admin/groups/{id}/members/{userId}` | `204`; both are idempotent. |

The admin routes answer `403 forbidden` to a signed-in user who is not an admin. Invalid input is `400` (`invalid_username`, `invalid_password`,
`invalid_role`, `invalid_group_name`, `invalid_request` for a body that is not JSON), a taken name is `409` (`username_taken`, `group_name_taken`),
and a missing user or group is `404 not_found`. No answer contains a password hash.

The server logs one line per request (`method`, `path`, `status`, `ms`; `/healthz` is not logged) and never logs headers, query strings, bodies, passwords or tokens.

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
| golang.org/x/crypto | v0.59.0 | BSD-3-Clause (bcrypt, for the password hashes) |
| golang.org/x/sys | v0.50.0 | BSD-3-Clause |

`go.mod` also lists github.com/mattn/go-isatty v0.0.24 (MIT) and github.com/ncruces/go-strftime v1.1.0 (MIT);
they are not linked into the Linux binary (`go version -m bin/slidev-spot` shows what is).

### npm packages shipped in the UI bundle

Only the Vue runtime and the router end up in the embedded UI: vue 3.5.46 and its @vue/runtime-dom, @vue/runtime-core,
@vue/reactivity and @vue/shared packages, and vue-router 4.6.5, all MIT.

### npm packages not shipped (build, test and the Vue compiler)

`ui/package-lock.json` has 342 packages: the six shipped ones above and 336 that are not in the bundle.
Of those 336, 316 are dev-only in the lock. The other 20 are not marked dev because vue or vue-router depends on them, but the runtime bundle
does not include them: the compiler and server-renderer packages, @babel/parser, postcss and the like, used when the UI is built,
typescript, an optional peer of vue, and @vue/devtools-api, which vue-router loads only in development builds. Those 336 by license:

| License | Packages |
|---|---|
| MIT | 296 |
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
