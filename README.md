**English** · [日本語](README.ja.md)

# slidev-spot

Self-hosted, single-container home for Slidev decks — share, search and present Markdown slides inside your team.

<img src="docs/assets/badge-release.svg" alt="release: v0.3.0"> <img src="docs/assets/badge-license.svg" alt="license: Apache-2.0"> <img src="docs/assets/badge-image.svg" alt="image: ghcr.io/riita10069/slidev-spot">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-list-en-dark.webp">
  <img src="docs/assets/hero-list-en-light.webp" alt="The home screen of slidev-spot: a search box and three deck cards with their titles, update dates and tags">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-deck-en-dark.webp">
  <img src="docs/assets/hero-deck-en-light.webp" alt="A deck open in slidev-spot: the Slidev slide as it was built, framed under its title, with Share and Full screen buttons">
</picture>

A deck is the SPA you built locally with `slidev build` together with the `slides.md` it came from.
slidev-spot stores and shows that pair as it is: it never builds or rewrites a deck.

<img src="docs/assets/demo-en.webp" alt="Animated demo: in a terminal, the CLI served by slidev-spot publishes a deck and prints its URL; then the app lists the new deck, opens it and turns two slides">

## What it does

### Sign in

A username and password, or single sign-on with your OpenID Connect provider, whose groups come along.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/signin-en-dark.webp">
  <img src="docs/assets/signin-en-light.webp" alt="The sign-in screen with a Sign in with SSO button above the username and password form">
</picture>

### Publish

One command in the deck's folder builds it and uploads the SPA with its `slides.md`; Settings shows the lines to copy.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/publish-en-dark.webp">
  <img src="docs/assets/publish-en-light.webp" alt="Settings, Publish from your terminal: the three commands that set the server URL and token and run the CLI, each with a Copy button">
</picture>

### View

Every deck looks exactly as it was built, theme, Vue components and all, served from a separate origin.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/view-en-dark.webp">
  <img src="docs/assets/view-en-light.webp" alt="A colleague's deck open on its second slide, a dark Mermaid sequence diagram, with a Full screen button">
</picture>

### Search

Titles, the text of every slide and tags, Japanese included, in the app, the CLI and MCP alike.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/search-en-dark.webp">
  <img src="docs/assets/search-en-light.webp" alt="The home screen searching for cache: one deck card with the text around the match and its tags">
</picture>

### Visibility and share links

Only you, your groups, everyone signed in or the public, and links that expire, for one version or the latest.
The owner can also delete a deck from its page with **Delete deck** and one confirmation; every version, share link and view count goes with it, and it can't be undone.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/share-en-dark.webp">
  <img src="docs/assets/share-en-light.webp" alt="The Share dialog: the four visibility levels with the sales group ticked, and a new share link with its Copy button">
</picture>

### Versions

Publishing again adds a version; every earlier one stays viewable and can be restored.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/versions-en-dark.webp">
  <img src="docs/assets/versions-en-light.webp" alt="The Versions list under a deck: version 2 marked Latest and version 1, each with its date and publisher">
</picture>

### Statistics

The owner sees how often a deck was opened, per day for 30 days, and the latest openings.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/stats-en-dark.webp">
  <img src="docs/assets/stats-en-light.webp" alt="The Views panel: 20 opens in all, a bar chart of opens per day over the last 30 days, and the recent opens with who and which version">
</picture>

### MCP for AI

An AI assistant signs in with OAuth and searches, reads and shares the decks you may see, as you.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/mcp-en-dark.webp">
  <img src="docs/assets/mcp-en-light.webp" alt="Settings, MCP clients: the MCP server URL to copy into a client, and Claude listed as an allowed client with a Revoke button">
</picture>

### Usage for admins

The **Usage** tab of the admin screen counts, week by week, how decks are published, opened, searched, shared, restored and deleted, and through which door. Each week shows the decks published, the deck openings, the AI client share and the total operations; pressing a week that has operations shows them by kind and by screen, CLI and MCP.

- **Counted**: a publish (a new deck or a new version), an opening, a search, a change of visibility or share links, a restore, and a deletion, once each when it succeeds.
- **Entry point**: taken from the credential the server checked, never from what the client says. Anything on `/mcp` is MCP, and so is an OAuth access token on `/api`; a personal `ssp_` token is the CLI; the session cookie, a deck shown from the decks origin in the app, and a share link are the screen.
- **Not stored**: the user, the deck ID, the title, the search words and the IP address. Only a number per ISO week (in UTC), kind and entry point is kept.
- **AI client share**: the CLI and MCP operations divided by all the operations of the week; a week with none has no share.

An admin reads the same numbers at `GET /api/admin/kpis`, as `decksPublished`, `decksOpened` and `aiClientOperationShare` (the `ai_client_operation_share` KPI) for each week; see [Usage counts](docs/reference.md#usage-counts) in the reference. The counts are best-effort and may undercount slightly.

## Why decks are Markdown

Slides are written in Markdown now, more and more of them by AI. A Slidev deck is a `slides.md` that a person or an agent writes,
reviews in a diff and builds into a small web app. slidev-spot is the place to put those decks and show them to the people who may
see them, with nothing in between:

- **The SPA you built is what people see.** The theme, the addons and the components are inside the build, so slidev-spot has no say in how a deck looks.
- **The Markdown is what gets searched and read.** The `slides.md` next to the build is what the search index, the CLI and the AI clients read, page by page.
- **AI is a first-class user.** An agent publishes with the same CLI as you and finds, quotes and shares decks over MCP, without a person clicking for it.

What it deliberately does not do:

- **No build.** The server never runs `slidev build`; the deck is built on the machine that publishes it.
- **No rewriting.** The files are stored and served byte for byte as uploaded, and the decks origin adds headers, never content.
- **No other formats.** No PowerPoint, Keynote or PDF import, and no PDF export. There is no editor in the browser either.

## How it works

Two origins: the app, and the decks origin that serves the decks' SPAs. A deck carries its author's JavaScript, so it never runs where
the app's cookies and API are.

```mermaid
flowchart LR
  viewer(["Browser"])
  subgraph app["App origin: PUBLIC_URL, port 3000"]
    ui["UI and /api<br/>session cookie, host-only"]
  end
  subgraph decks["Decks origin: DECKS_URL, port 3001"]
    spa["The deck's SPA<br/>the author's JavaScript"]
  end
  viewer -->|"sign in, open a deck"| ui
  ui -->|"iframe with a signed grant for one version"| spa
  spa -.-x|"fetch /api: refused with 403, no cookie, no CORS"| ui
```

A publish, from `slidev build` to a viewer:

```mermaid
sequenceDiagram
  participant You as You or an AI agent
  participant CLI as CLI from /cli/slidev-spot.tgz
  participant App as App origin
  participant Decks as Decks origin
  participant Viewer
  You->>CLI: publish .
  CLI->>CLI: slidev build, dist/ and slides.md
  CLI->>App: POST /api/decks with a token
  App-->>CLI: the deck's URL, version n
  Viewer->>App: open /decks/{id}
  App-->>Viewer: the page and a frame URL with a 60 s grant
  Viewer->>Decks: GET /?spot_grant=...
  Decks-->>Viewer: the SPA as built, if the viewer may see it
```

## Who sees what

A deck starts `private` and keeps its visibility when it is published again. Its owner sets it in **Share**, with the API or over MCP.

| Visibility | You (the owner) | Members of the deck's groups | Anyone signed in | Signed out |
|---|---|---|---|---|
| `private` (the default) | yes | no | no | no |
| `groups` | yes | yes | no | no |
| `signed_in` | yes | yes | yes | no |
| `public` | yes | yes | yes | yes |
| a share link, at any level | yes | whoever holds the link | whoever holds the link | whoever holds the link |

- `groups` shares with groups you are a member of; a member who leaves the group stops seeing the deck at the next request.
- A share link (`/s/<token>`) shows one deck, pinned to one version or following the latest, for viewing only, until it expires
  (1 hour to 90 days, 7 days by default) or its owner revokes it.
- Admins manage users and groups; they do not see other people's decks.
- The rule is the same everywhere: the app, the API, the CLI, MCP and the decks origin. A deck you may not see answers exactly as one that does
  not exist, so not even its existence leaks.

## Quick start

You need Docker, and Node.js 22 or later for the CLI.

1. Start slidev-spot from the published image:

   ```sh
   docker run -d --name slidev-spot -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v slidev-spot-data:/data -e PUBLIC_URL=http://localhost:3000 -e DECKS_URL=http://localhost:3001 -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=choose-a-password ghcr.io/riita10069/slidev-spot:0.3.0
   ```

   The ports are published on this machine only. To serve other machines, put a reverse proxy on this machine in front of it
   (see [Behind a reverse proxy](#behind-a-reverse-proxy)) instead of widening the published ports.

   Contributors can build the image from a checkout instead:

   ```sh
   git clone https://github.com/riita10069/slidev-spot.git
   cd slidev-spot
   docker build -t slidev-spot .
   docker run -d --name slidev-spot -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v slidev-spot-data:/data -e PUBLIC_URL=http://localhost:3000 -e DECKS_URL=http://localhost:3001 -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=choose-a-password slidev-spot
   ```

   Choose your own password (8 to 72 bytes). On its first start, with no admin in the database, slidev-spot creates the admin named by
   `ADMIN_USERNAME` and `ADMIN_PASSWORD`; without them it logs which variable is missing and exits. Once an admin exists they are ignored,
   so changing them never overwrites an account. `GET /healthz` answers `200 ok` once the server accepts requests.

2. Sign in at http://localhost:3000 as `admin` (open exactly `PUBLIC_URL`: `http://127.0.0.1:3000` is another origin and its sign-in is refused).

3. Make an API token for the CLI, here from the command line (or in **Settings → API tokens**, then `export SLIDEV_SPOT_TOKEN=<the token>`):

   ```sh
   export SLIDEV_SPOT_URL=http://localhost:3000
   export SLIDEV_SPOT_TOKEN="$(docker exec slidev-spot /slidev-spot token create --user admin --name cli)"
   ```

4. Write a minimal deck:

   ```sh
   mkdir my-first-deck && cd my-first-deck
   cat > slides.md <<'EOF'
   ---
   title: My first deck
   tags: [demo]
   ---

   # My first deck

   Published with slidev-spot

   ---

   # Second slide

   Written in Markdown, shown as built
   EOF
   ```

5. Publish it with the CLI the server serves:

   ```sh
   npx http://localhost:3000/cli/slidev-spot.tgz publish .
   ```

   The first publish fetches the CLI, `@slidev/cli` and the deck's theme from the npm registry, which took about two minutes with an empty npm cache; npx caches them after that.

6. Open the URL it prints (`http://localhost:3000/decks/<id>`). The deck is `private`; **Share** opens it to your groups, everyone signed in or the public, or makes a share link.

The image is one process on `gcr.io/distroless/static-debian12:nonroot` (uid 65532): no shell and no Node at runtime.
By default everything it keeps (the SQLite database and the deck files) lives in the `/data` volume, and nothing else is needed: no database server,
no object storage. `DATABASE_URL` moves the data to PostgreSQL and the `S3_*` variables move the deck files to an S3-compatible bucket
(see [PostgreSQL and S3-compatible storage](docs/reference.md#postgresql-and-s3-compatible-storage)); both are optional and independent of each other.

## Single sign-on (OIDC)

Set the three `OIDC_*` variables and the sign-in screen gets a **Sign in with SSO** button above the password form:

```sh
docker run -d --name slidev-spot -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v slidev-spot-data:/data -e PUBLIC_URL=http://localhost:3000 -e DECKS_URL=http://localhost:3001 -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=choose-a-password -e OIDC_ISSUER=https://idp.example.com -e OIDC_CLIENT_ID=slidev-spot -e OIDC_CLIENT_SECRET=the-client-secret slidev-spot
```

The three `OIDC_*` variables turn on single sign-on together: set all three or none. When only some are set, slidev-spot logs one line naming the
missing ones and exits without starting, and it does the same when `OIDC_ISSUER` is not an absolute `http` or `https` URL.
It contacts the provider only when someone signs in, so a provider that is down does not stop it from starting;
the SSO button then reports the provider as unreachable, and password sign-in keeps working.
At the provider, register a confidential client for the authorization code flow with:

- the redirect URI `$PUBLIC_URL/auth/oidc/callback`, exactly (for example `https://slides.example.com/auth/oidc/callback`);
- the scopes `openid profile email groups`, and a `groups` claim in the ID token (a list of group names) if the groups should come across;
- ID tokens signed with RS256 (other algorithms are refused), and the client secret sent with HTTP Basic (`client_secret_basic`),
  or in the form body when the provider offers only `client_secret_post`.

PKCE (`S256`), `state` and `nonce` are always used. With an `https` issuer, the authorization, token and JWKS endpoints in its discovery document
must be `https` too.

- An SSO account is found by the provider's issuer and the token's `sub`; its username is `preferred_username`, else `email`, else `sub`.
- The `groups` claim (a list of names) is read on every sign-in: each name becomes a group, created as needed, and the user joins it and leaves
  the provider's groups the claim no longer names. These groups are marked **From IdP** on the admin screen and are read-only there and in the
  admin API: the provider decides who is in them. Groups an admin made are separate, even with the same name, and an admin can still add SSO users to them.
- SSO users always have the role `user`; admin rights stay with local accounts, which keep signing in with their password even when the provider is down.

Everything else about signing in, sessions and SSO accounts is in the [reference](docs/reference.md#signing-in).

## Why the decks origin is a different origin

A deck SPA contains JavaScript written by whoever uploaded it, so it never runs on the app origin.
The decks origin (`DECKS_URL`) is a different origin from the app (`PUBLIC_URL`), and the server refuses to start when the two name the same origin.
The browser's same-origin policy then keeps deck code from reading the app's pages and API responses. The session cookie is host-only and
`HttpOnly`, and the app refuses requests that come from a deck, so a deck's script can neither read the session nor act as its viewer. The decks
origin opens a deck only with a short-lived grant from the app and checks on every request that the viewer may still see it.
The details are in the [reference](docs/reference.md#why-decks-are-on-a-separate-origin).

### Behind a reverse proxy

Behind a reverse proxy, give the two origins two hostnames that are sibling subdomains of one site, such as `app.example.com` for `PUBLIC_URL`
and `decks.example.com` for `DECKS_URL`, and set `PUBLIC_URL` and `DECKS_URL` to them. Two hosts are two origins, so a deck's script still cannot read the app,
and the session cookie is host-only, so the decks host never receives it. Keep them on one site rather than on two unrelated domains: in the app's page
the deck's frame is then not a third party, so browsers that block third-party cookies (Safari by default, and any browser with that setting) still keep
the decks origin's cookie (see [How the decks origin serves a deck](docs/reference.md#how-the-decks-origin-serves-a-deck)). Decks on another site work only in browsers
that allow partitioned cookies in frames. The decks cookie has been tested only with both origins on one site.
The proxy must pass the browser's `Host` header through unchanged (for nginx, `proxy_set_header Host $host;`): the app compares it with `Origin` to tell its own pages from others.

With nginx, two server blocks (TLS left out); `client_max_body_size` lets a publish of up to 200 MB through:

```nginx
server {
  server_name app.example.com;
  client_max_body_size 200m;
  location / {
    proxy_pass http://127.0.0.1:3000;
    proxy_set_header Host $host;
  }
}
server {
  server_name decks.example.com;
  location / {
    proxy_pass http://127.0.0.1:3001;
    proxy_set_header Host $host;
  }
}
```

and start slidev-spot with `-e PUBLIC_URL=https://app.example.com -e DECKS_URL=https://decks.example.com`.

## For AI clients

An AI agent uses slidev-spot through the same doors as you: the CLI to publish, search and delete, and MCP to find, read, quote and share.

Which clients can publish depends on what they can run. A client that runs shell commands that can reach the server, such as a coding agent in
your terminal whose sandbox allows network access, publishes with the CLI below. A client that only speaks MCP, such as a chat app with a custom connector, cannot
publish: the three MCP tools find, read and share decks, and none of them takes files. To use a deck from such a client, publish it with the CLI
first, yourself or through an agent with a shell, then find, read, quote and share it from the MCP client.

### Publishing with the CLI

The server hands out its own CLI at `/cli/slidev-spot.tgz`, without sign-in, so `npx` runs the CLI that matches the server.
With a personal API token (from **Settings → API tokens**, or `docker exec slidev-spot /slidev-spot token create --user <name> --name <label>`),
in the deck's folder:

```sh
export SLIDEV_SPOT_URL=http://localhost:3000
export SLIDEV_SPOT_TOKEN=<token>
npx http://localhost:3000/cli/slidev-spot.tgz publish .
npx http://localhost:3000/cli/slidev-spot.tgz search 導入 --tag sales
npx http://localhost:3000/cli/slidev-spot.tgz delete <id> --yes
```

`publish` builds the deck with the deck's own Slidev (or `@slidev/cli` from npm for a bare `slides.md`), or uploads an existing build with
`--prebuilt dist`, and prints the deck's URL alone on standard output. `--json` prints exactly one JSON object whatever happens, and the exit code
is `0`, `2` for a command line it cannot run, or `1`, so an agent can act on the result without parsing prose. Publishing the same name again adds a version.

`delete` deletes one of your decks with all its versions, share links and views. It cannot be undone.
It takes the deck URL that `publish` and `search` print (or the id in their `--json` output), and only the deck's owner can delete it.
On a terminal, without `--json`, it names the deck and asks to confirm first. `--yes` (`-y`) deletes without asking, and is the way for agents and scripts.
Without a terminal or with `--json`, and without `--yes`, it refuses before sending anything. It needs a personal API token, and an OAuth access token is refused.

The CLI is not on npm, so do not run plain `npx slidev-spot`: `npx` would fetch whatever package has that name on the registry.
Every option, error code and the build rules are in the [reference](docs/reference.md#the-cli).

### MCP

Add `PUBLIC_URL/mcp` (here `http://localhost:3000/mcp`) to an MCP client such as Claude as a remote (Streamable HTTP) server. Nothing else
is configured: the client learns from the first `401` where to sign in, registers itself with OAuth, and opens your browser on slidev-spot's
sign-in and consent page. Once you allow it, it acts as you, seeing only the decks you may see, with three tools:

| Tool | What it does |
|---|---|
| `search_decks` | Finds decks by words (`query`) and `tag`, as the search box does. |
| `read_deck` | Reads a deck's Markdown page by page (`deck_id`, `from_page`, `to_page`), each page with its URL to quote. |
| `set_visibility` | Changes who may see one of your decks (`deck_id`, `level`, `groups`). |

**Settings → MCP clients** lists every client you allowed; Revoke ends its tokens at once.
A real `read_deck` call, captured in a sandbox with the factory playbook's MCP probe (a small JSON-RPC client; its `token.mjs` gets the access token through the same OAuth sign-in, as the test identity provider's user `u-aiko`) on its sales-pitch sample deck, published by that user; your deck ids will differ:

```sh
MCP_TOKEN="$(node .formica/playbooks/riita10069__slidev-spot/e2e/token.mjs http://localhost:3000 u-aiko)" \
  node .formica/playbooks/riita10069__slidev-spot/mcp/call.mjs http://localhost:3000 read_deck '{"deck_id":"aa5ec7fef0579f2f","from_page":1,"to_page":2}'
```

The probe posts the JSON-RPC request `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_deck","arguments":{"deck_id":"aa5ec7fef0579f2f","from_page":1,"to_page":2}}}`
to `/mcp` with the access token and prints the text of the tool's result, which is this JSON (the deck has 4 pages; `from_page` and `to_page` asked for the first two):

```json
{"id":"aa5ec7fef0579f2f","title":"Lumen Analytics — 導入のご提案","url":"http://localhost:3000/decks/aa5ec7fef0579f2f","page_count":4,"pages":[{"page":1,"url":"http://localhost:3000/decks/aa5ec7fef0579f2f/1","markdown":"# Lumen Analytics\n\n導入のご提案 · Proposal\n\n<img src=\"/logo.svg\" class=\"w-24 mt-8\" alt=\"Lumen logo\">\n\n<!--\n最初に会社の紹介を三十秒で。Keep this under thirty seconds.\n-->"},{"page":2,"url":"http://localhost:3000/decks/aa5ec7fef0579f2f/2","markdown":"## 課題 · Problem\n\n- レポートが週に一度しか出ない\n- 数字の定義が部署ごとに違う\n- Reports arrive once a week\n\n::right::\n\n## 解決 · Solution\n\n- 毎朝 9 時に自動で配信\n- 指標の定義を一か所で管理\n- Metrics defined once"}]}
```

The OAuth endpoints, the protocol details and the API are in the [reference](docs/reference.md#oauth-for-ai-agents).

## Configuration

Everything is set with environment variables. **Read by** says which program reads each one: the server (the `slidev-spot` binary and image,
`slidev-spot token create` included) or the CLI (`slidev-spot publish`, `search` and `delete`). The rows from `HTTPS_PROXY` down are read by the libraries
slidev-spot uses, not by its own code, and need setting only on networks or hosts that call for them.
`make test` checks this table against the code (`test/e2e/tools/env-table.ts`): a variable the code reads without a row here, or a row for one it does not read, fails it.

| Variable | Read by | Purpose | Default | Required |
|---|---|---|---|---|
| `PORT` | server | Port of the app origin: the UI and the API. | `3000` | no |
| `DECKS_PORT` | server | Port of the decks origin, which serves the deck SPAs. Must differ from `PORT`. | `3001` | no |
| `DATA_DIR` | server | Directory for the SQLite database and the deck files. With `DATABASE_URL` it holds no database, and with the `S3_*` variables only the uploads being written (`decks/.staging`). | `/data` in the image, `./data` for the bare binary | no |
| `DATABASE_URL` | server | A `postgres://` or `postgresql://` URL of a PostgreSQL database to keep the data in instead of the SQLite file in `DATA_DIR`. slidev-spot applies its migrations at start, and exits with one line when the database cannot be reached. Logged with the password hidden and without the query. | none (SQLite in `DATA_DIR`) | no |
| `S3_ENDPOINT` | server | `scheme://host[:port]` of an S3-compatible server to keep the deck files in, such as `https://s3.eu-west-1.amazonaws.com` or `http://minio:9000` (`http` means no TLS). No path, query or user part. | none (deck files in `DATA_DIR`) | with the other `S3_*` (all four or none) |
| `S3_BUCKET` | server | The bucket for the deck files. It must exist already; slidev-spot does not create it. | none | with the other `S3_*` |
| `S3_ACCESS_KEY_ID` | server | Access key for that bucket. Never logged. | none | with the other `S3_*` |
| `S3_SECRET_ACCESS_KEY` | server | Its secret. Never logged. | none | with the other `S3_*` |
| `S3_REGION` | server | Region of the bucket, for servers that need it to sign requests. When empty, the client asks the server for the bucket's location. | none (asked of the server) | no |
| `PUBLIC_URL` | server | URL of the app origin as browsers reach it (an absolute `http` or `https` URL). | `http://localhost:$PORT` | no |
| `DECKS_URL` | server | URL of the decks origin as browsers reach it. Must be a different origin from `PUBLIC_URL`. | `http://localhost:$DECKS_PORT` | no |
| `ADMIN_USERNAME` | server | Username of the first admin: 1 to 64 of `a-z`, `0-9`, `.`, `_`, `-` (uppercase letters are lowercased). Used only while there is no admin. | none | on the first start |
| `ADMIN_PASSWORD` | server | Initial password of the first admin, 8 to 72 bytes. Used only while there is no admin, and never logged. | none | on the first start |
| `OIDC_ISSUER` | server | Issuer URL of the OpenID Connect provider (an absolute `http` or `https` URL; a trailing slash is dropped). Its discovery document is read from `$OIDC_ISSUER/.well-known/openid-configuration`. | none (SSO off) | with the other `OIDC_*` (all three or none) |
| `OIDC_CLIENT_ID` | server | Client ID of slidev-spot at the provider. | none (SSO off) | with the other `OIDC_*` |
| `OIDC_CLIENT_SECRET` | server | Client secret of that client. Never logged. | none (SSO off) | with the other `OIDC_*` |
| `SLIDEV_SPOT_URL` | CLI | The server to publish to, search and delete from, such as `http://localhost:3000`. `--url` overrides it. | none | unless `--url` is given |
| `SLIDEV_SPOT_TOKEN` | CLI | The API token (**Settings → API tokens**). `--token` overrides it. Left out of the environment of `slidev build`, and masked in the CLI's messages. | none | unless `--token` is given |
| `LC_ALL` | CLI | The first non-empty of `LC_ALL`, `LC_MESSAGES` and `LANG` picks the language of the CLI's messages: Japanese when it starts with `ja`, else English. | none (the system's locale) | no |
| `LC_MESSAGES` | CLI | See `LC_ALL`. | none | no |
| `LANG` | CLI | See `LC_ALL`. | none | no |
| `HTTPS_PROXY` | server and CLI | Proxy for the server's requests to the OIDC provider and the S3 server (Go's `http.ProxyFromEnvironment`; the lowercase forms work too), and for the CLI's requests when Node runs with `NODE_USE_ENV_PROXY=1`. | none (direct) | no |
| `HTTP_PROXY` | server and CLI | The same, for `http` URLs (in the CLI, again only with `NODE_USE_ENV_PROXY=1`). | none (direct) | no |
| `NO_PROXY` | server and CLI | Hosts to reach without the proxy (in the CLI, only with `NODE_USE_ENV_PROXY=1`). | none | no |
| `SSL_CERT_FILE` | server | A PEM file of CA certificates to trust instead of the system's, for TLS to the OIDC provider, the S3 server and PostgreSQL, such as a private CA. | the system's CA certificates | no |
| `SSL_CERT_DIR` | server | Directories of CA certificates to trust instead of the system's, for the same connections (separated by `:`). | the system's CA directories | no |
| `PG*` | server | With `DATABASE_URL`, the libpq variables (`PGHOST`, `PGPASSWORD`, `PGSSLMODE`, `PGSSLROOTCERT` and the rest) fill in what the URL leaves out. | none | no |
| `HOME` | server | With `DATABASE_URL`, where `~/.pgpass`, `~/.pg_service.conf` and the client certificates in `~/.postgresql` are looked for. | the user's home | no |
| `SQLITE_TMPDIR` | server | Directory for SQLite's temporary files (without `DATABASE_URL`). | `TMPDIR`, else the first writable of `/var/tmp`, `/usr/tmp`, `/tmp` and the current directory | no |
| `TMPDIR` | server and CLI | Temporary directory: for SQLite's temporary files when `SQLITE_TMPDIR` is not set, and for the archive the CLI uploads. | server: the first writable of `/var/tmp`, `/usr/tmp`, `/tmp` and the current directory; CLI: `TMP`, else `TEMP`, else `/tmp` | no |
| `TMP` | CLI | The CLI's temporary directory when `TMPDIR` is not set. | none | no |
| `TEMP` | CLI | The CLI's temporary directory when neither `TMPDIR` nor `TMP` is set. | none | no |

## License and more

slidev-spot is licensed under the [Apache License 2.0](LICENSE).

- [docs/reference.md](docs/reference.md): the API, share links, OAuth and MCP in detail, the CLI's options and exit codes, search, where the data lives,
  PostgreSQL and S3, development, the end-to-end tests, and the dependencies and their licenses.
- [CONTRIBUTING.md](CONTRIBUTING.md): what CI checks, how to run it locally and the rules for tests (English and 日本語).
- [docs/releases/v0.1.0.md](docs/releases/v0.1.0.md): the notes of the first release.
- [docs/releases/v0.2.0.md](docs/releases/v0.2.0.md): the notes of release 0.2.0.
- [docs/releases/v0.3.0.md](docs/releases/v0.3.0.md): the notes of release 0.3.0.
