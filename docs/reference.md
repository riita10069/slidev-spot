# slidev-spot reference

Everything slidev-spot does, in detail. The [README](../README.md) is the short tour: what it is, the
[quick start](../README.md#quick-start), single sign-on, the reverse proxy, the AI clients and the
[configuration](../README.md#configuration) table. This page is the rest.

- [Signing in](#signing-in) and [single sign-on (OIDC)](#single-sign-on-oidc)
- [PostgreSQL and S3-compatible storage](#postgresql-and-s3-compatible-storage)
- [Why decks are on a separate origin](#why-decks-are-on-a-separate-origin)
- [API](#api): [share links](#share-links), [OAuth for AI agents](#oauth-for-ai-agents), [the MCP server](#mcp-server),
  [tokens from the command line](#tokens-from-the-command-line), [how the decks origin serves a deck](#how-the-decks-origin-serves-a-deck)
- [The CLI](#the-cli), [publishing decks](#publishing-decks), [finding decks](#finding-decks), [where the data lives](#where-the-data-lives)
- [Development](#development) and [end-to-end tests](#end-to-end-tests)
- [Dependencies and licenses](#dependencies-and-licenses)

## Signing in

Every page except the sign-in screen and the page of a public deck (`/decks/<id>`, `/decks/<id>/<n>` at a slide, and `/decks/<id>/versions/<n>` for each version it has) needs a session. Signed out, any other page (`/`, `/admin`, a path that does not exist,
the page of a deck that is not public or does not exist) redirects to `/signin`, and every `/api` path answers the same `401` (see [API](#api)), except
`GET /api/decks/{id}` and its version reads of a public deck. For an app page other than home, the redirect keeps the page's path (`/signin?next=%2Fadmin`;
the server's redirect drops the query, while a page the app was already showing keeps it), and signing in opens that page, so a link someone sent you still works after you sign in. A `next` that is not a path on the app opens the home page.

A deck's page is `/decks/<id>`; `/decks/<id>/<n>` opens the same deck at slide `n` (from 1), under the same rule, and its sign-in redirect keeps the slide. The app frames the deck's SPA at `/<n>`, with `#/<n>` as well, so the slide opens whichever `routerMode` the deck was built with.

- Sign in with a username and password. Usernames are case-insensitive (`Ben` signs in as `ben`).
  A wrong password and an unknown username get the same message, so the screen does not tell which usernames exist.
- After 5 consecutive failed sign-ins for one username, its sign-in is refused for 30 seconds, and each further failure doubles that, up to 15 minutes.
  The counts are kept in memory per username and are forgotten once 15 minutes have passed since both the last failure and the end of its lock
  (so a username at the full 15-minute lock is forgotten 30 minutes after its last failure), or on a restart.
- A session lasts 14 days. **Sign out** in the header ends it on the server, so the old cookie no longer works anywhere.
- An admin has an **Admin** link in the header. There they create users (with the role `user` or `admin` and an initial password),
  remove users (which ends their sessions at once; the last admin cannot be removed), create and remove groups, and add and remove members.
  A user who is not an admin never sees that screen: `/admin` sends them home and the admin API answers `403`.

The first admin comes from `ADMIN_USERNAME` and `ADMIN_PASSWORD` on the first start; everyone else is created on the admin screen or with the admin API,
or signs in with SSO.

### Single sign-on (OIDC)

With the three `OIDC_*` variables set (see [Configuration](../README.md#configuration)), the sign-in screen also has a **Sign in with SSO** button
(the password form stays below it). It sends the browser to the identity provider and back to `/auth/oidc/callback`, which signs the user in
and opens the page they were going to (the same `next` rule as above). A failed or cancelled sign-in comes back to the sign-in screen with a message
and creates no session; when the provider cannot be reached the message says so and suggests the password form.

- An SSO account is found by the provider's issuer and the token's `sub`, not by its name. Its username is the token's `preferred_username`,
  or else `email`, or else `sub`, and is updated on every sign-in.
- Its groups are refreshed from the ID token's `groups` claim on every sign-in: groups the claim names are created as needed and the user
  is added to them, and the user leaves every group from the provider the claim no longer names. The claim is a list of names (a single string
  counts as one group); a missing claim, one of another type, or a list with an entry that is neither a string nor `null` means no groups. Names are
  trimmed of surrounding whitespace (tabs and newlines too), and then a name that is empty (a `null` entry is one), longer than 64 characters or still
  contains a control character is skipped. Groups an admin made on the admin screen are not touched by this,
  so an admin can still add an SSO user to them.
- Groups from the provider are marked **From IdP** on the admin screen and are read-only there and in the admin API (`409 idp_group`): the provider
  decides who is in them. They are separate from a local group with the same name. A group from the provider stays, with no members, after its
  last member signs in without it.
- SSO users always have the role `user`. Admin rights stay with local accounts, so the provider cannot make anyone an admin.
- SSO accounts and local (password) accounts are separate, even with the same username: an SSO sign-in never signs in as, links to or changes
  a local account, and a password never signs in as an SSO account. SSO users have no password and are marked **SSO** in the user list.
- The local admin and every other local account always sign in with their password, also when the provider is down, refuses the client
  or publishes a configuration slidev-spot cannot use, so trouble at the provider never locks the admins out. (An incomplete or invalid
  `OIDC_*` setting is different: slidev-spot does not start until it is fixed; see [Configuration](../README.md#configuration).)

## PostgreSQL and S3-compatible storage

With none of `DATABASE_URL` and the `S3_*` variables set, slidev-spot keeps the SQLite database and the deck files in `DATA_DIR`, and that is the whole setup:
`docker run` with one volume, as in [the quick start](../README.md#quick-start). For several replicas or managed backups, two switches move the data out of the volume.
They are independent: set either one, both or neither.

- `DATABASE_URL` keeps users, groups, sessions, tokens, decks, versions, share links, views and the search index in PostgreSQL instead of
  `DATA_DIR/slidev-spot.db`, as well as every other table: OAuth clients and tokens, and the key that signs the decks origin's grants.
  The one extension it uses is `pg_trgm`, for the search index; the first start runs `CREATE EXTENSION IF NOT EXISTS pg_trgm`,
  which PostgreSQL 13 and later let the database's owner run (CI tests PostgreSQL 17.6). Its user needs to create tables and that extension in
  the database, as the database's owner can.
- `S3_ENDPOINT`, `S3_BUCKET`, `S3_ACCESS_KEY_ID` and `S3_SECRET_ACCESS_KEY` keep the deck files (each version's `slides.md` and build) in that bucket
  instead of `DATA_DIR/decks`. Set all four or none: with only some, slidev-spot logs one line naming the missing ones and exits.
  The keys need to list, read, write and delete objects in the bucket. Path-style addressing (`http://host/bucket/key`) is chosen automatically
  for MinIO, `rclone serve s3` and every other endpoint except Amazon S3, Google Cloud Storage and Alibaba OSS, which get virtual-host style
  (unless the bucket's name has a dot and the endpoint is `https`), so nothing has to be set for it.
  Uploads are still unpacked in `DATA_DIR/decks/.staging` first, and the decks origin reads every file from the bucket itself:
  a browser never gets a redirect, a presigned URL or the bucket's address, so the same rules decide who sees a deck.

At start, before it listens, slidev-spot checks that it can reach the database and the bucket, and exits with one line naming what it could not reach
(the database URL without its password, the bucket and the endpoint, never a key). Afterwards `GET /healthz` answers `503` while either cannot be reached.
The `ready` log line says which ones are in use (`database=sqlite` or `postgres`, `files=volume` or `s3`).
slidev-spot does not move existing data between them: a new `DATABASE_URL` or bucket starts empty. Take care when switching only one of them:
on start, before it listens, slidev-spot deletes the deck files that the database in use does not name (see [Where the data lives](#where-the-data-lives)),
so an existing `DATA_DIR/decks` started with a new, empty `DATABASE_URL`, or an existing bucket started with another database, loses its deck files.
Keep the old database and deck files until the data has been copied over, and start a new database with a new `DATA_DIR` or bucket.

## Why decks are on a separate origin

A deck SPA contains JavaScript written by whoever uploaded it, so it never runs on the app origin.
The decks origin (`DECKS_URL`) is a different origin from the app (`PUBLIC_URL`), and the server refuses to start when the two name the same origin.
The browser's same-origin policy then keeps deck code from reading the app's pages and API responses.

Cookies are scoped by host, not by port, so on one host with two ports (the `docker run` of the [quick start](../README.md#quick-start)) a browser still attaches the app's cookies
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

The JSON API is on the app origin under `/api`. Every path except `POST /api/session` and the few below needs a session; signed out, every other `/api` path,
known or not, answers the same `401 {"error":{"code":"unauthenticated","message":"Sign in to continue."}}`. The deck path that answers more signed out
is `GET /api/decks/{id}` (and `GET /api/decks/{id}/versions`, `GET /api/decks/{id}/versions/{n}`) with no `Authorization` header: a `public` deck answers `200`, and any other deck, hidden or missing, answers that same `401`,
so a signed-out client still cannot tell which decks exist. `GET /api/shared/{token}` needs no session at all (see [Share links](#share-links)), nor does `POST /api/views`, whose view key is the credential (any session or `Authorization` header is ignored). One check comes before all of this: a state-changing request
(`POST`, `PUT`, `DELETE`, ...) whose `Origin` or `Referer` is not on `PUBLIC_URL`'s origin, from a browser without either, or with a body that is not
`Content-Type: application/json` gets `403 forbidden`, signed in or not (see [above](#why-decks-are-on-a-separate-origin)).
A multipart publish (`POST /api/decks`) is the one body that is not JSON; with the cookie it needs an `Origin` or `Referer` on `PUBLIC_URL`'s origin, even from curl.
A client that is not a browser (curl, a script) sends neither header and is not refused for its origin, but a request with a body must still be JSON
(with curl, `-H 'Content-Type: application/json'` next to `-d`). The API sends no CORS headers.

A script, the CLI or an AI agent can use a personal API token instead of the cookie: `Authorization: Bearer ssp_...` (the scheme in any case),
or an OAuth access token on the deck routes (see [OAuth for AI agents](#oauth-for-ai-agents)).
Anyone signed in makes and revokes their own tokens on the Settings screen (`/settings`, linked from the header); a new token is shown there once
and never again: the server stores only its SHA-256 hash, so a lost token cannot be shown again, only revoked and replaced.
The token acts as the user who made it, the cookie is then ignored, and no `Origin`, `Referer` or JSON check applies, since a browser never
sends the header by itself. A revoked, unknown or malformed token, or another scheme, gets `401 invalid_token` with
`WWW-Authenticate: Bearer error="invalid_token"`. `POST` and `DELETE /api/session` use the cookie only.

Every error has one shape, `{"error":{"code":"<code>","message":"<sentence>"}}`. `code` is stable and is what a client should act on;
`message` is a short English sentence for a person reading the response and may change. Below, an answer such as `409 last_admin`
means that status with that `code`.

| Request | Answer |
|---|---|
| `POST /api/session` `{"username","password"}` | `204` and the session cookie (14 days). `401 invalid_credentials` for a wrong password and an unknown user alike, `429 too_many_attempts` while the username is throttled, `403 forbidden` from a page on another origin. |
| `DELETE /api/session` | Ends the session, expires the cookie, `204`. |
| `GET /api/me` | `{"id","username","role","source"}`. `source` is `local` for a password account and `sso` for one that signs in with SSO. |
| `GET /api/tokens` | Your API tokens, newest first: `{"tokens":[{"id","name","createdAt"}]}`, `createdAt` in RFC 3339. The tokens themselves are never listed. |
| `POST /api/tokens` `{"name"}` | `201 {"id","name","createdAt","token"}`. This is the only time the raw `token` is shown. `400 invalid_token_name` unless the name is 1-64 characters. |
| `DELETE /api/tokens/{id}` | `204`; the next request with the token gets `401 invalid_token`. Another user's token or a missing one is `404 not_found`. |
| `GET /api/oauth/clients` | The OAuth (MCP) clients you allowed, latest first: `{"clients":[{"id","name","approvedAt"}]}`, `approvedAt` in RFC 3339. |
| `DELETE /api/oauth/clients/{id}` | `204`: your approval is taken away with the client's codes and tokens, so its next request gets `401`. A client you did not allow, another user's included, is `404 not_found`. |
| `POST /api/decks` (multipart) | Publishes a deck; see [Publishing decks](#publishing-decks). `201` for a new deck, `200` when it added a version to your deck of that name, both `{"id","name","title","tags","version","url","updatedAt","owner","visibility"}`; `version` is the number of the version this publish added (`1` for a new deck). Every deck answer carries `version`, the number of its latest version. |
| `GET /api/decks` | The decks you may see (your own, and others' decks whose visibility lets you in: `signed_in`, `public`, or `groups` with a group you are a member of now), the latest updated first: `{"decks":[{"id","name","title","tags","version","url","updatedAt","owner"}]}`. `owner` is whether the deck is yours; only on your own decks is there also `visibility`, `{"level","groups":[{"id","name","source"}]}` as `GET /api/decks/{id}/visibility` answers it. `tags` is the `tags:` list of the slides.md headmatter (ASCII letters in lower case), always an array. `url` is the deck's page in the app (`/decks/<id>` on `PUBLIC_URL`), never an address on the decks origin, `updatedAt` RFC 3339. |
| `GET /api/decks?q=<words>&tag=<tag>` | Only the decks that match; see [Finding decks](#finding-decks). With `q`, a deck whose slides.md text contains a word also has a `snippet`, the plain text around the first such match with the markup left out (a deck found only by its title, its tags or a word in the markup has none). Either parameter may be left out. `400 invalid_request` for a `q` over 1024 bytes or not valid UTF-8. |
| `GET /api/decks/{id}` | The deck, with the same fields plus `frameUrl`: `DECKS_URL/?spot_grant=<grant>`, and `viewKey`, the same grant, for `POST /api/views`. `frameUrl` opens the deck's SPA on the decks origin (see [How the decks origin serves a deck](#how-the-decks-origin-serves-a-deck)). Every call issues a new grant, to every caller who may see the deck, naming the deck, its latest version, its owner and the caller; the decks origin checks the same rule again on every request. A deck you may not see and a missing one are the same `404 not_found`. Signed out (no valid session and no `Authorization` header), a `public` deck answers `200` with a grant for no one, and any other deck, hidden or missing, the same `401 unauthenticated` as every signed-out path. A deck starts `private` and keeps its visibility when published again. |
| `DELETE /api/decks/{id}` | Deletes your deck, `204` with no body. Only its owner may, with the session cookie (the same `Origin` rules as every other write) or a personal `ssp_` token. Every version goes with it, and its share links, group visibility, view counts and search entry, and the stored SPA files and slides.md of every version; it can't be undone. Someone else's deck, an admin's request included, and a missing one are the same `404 not_found`; signed out it is `401 unauthenticated`. An OAuth access token gets `403 forbidden`, and the MCP server has no tool that deletes. |
| `GET /api/decks/{id}/versions` | The deck's versions, newest first: `{"versions":[{"version","title","publishedAt","publishedBy","restoredFrom","url","latest"}]}`. `publishedAt` is RFC 3339, `publishedBy` the publisher's username (left out for a signed-out reader of a `public` deck, who is shown no user's name), `restoredFrom` the number of the version a rollback brought back (left out for an upload), `url` the version's page in the app (`PUBLIC_URL/decks/<id>/versions/<n>`; the server lets a signed-out visitor of a `public` deck through to it), and `latest` is `true` for the newest one only. Who may read it, and what everyone else gets, is the same as for `GET /api/decks/{id}`, signed out too. |
| `GET /api/decks/{id}/versions/{n}` | Version `n` as it was published, in the shape of `GET /api/decks/{id}`: its `title`, `tags` and `version` `n`, `updatedAt` when it was published, `latestVersion` the number of the deck's newest version, `url` the version's page, and `frameUrl` with a new grant naming version `n` (and that grant as `viewKey`). `n` is a positive decimal without sign or leading zero; anything else, a version the deck does not have, and a deck you may not see are the same `404 not_found` (the one `401` signed out), as for a missing deck. |
| `POST /api/decks/{id}/rollback` `{"version"}` | Brings back version `version` of your deck by adding a new version with its content, title and tags, published by you now (`restoredFrom` names it); no file is copied or removed. `201` with the deck at its new latest version, in the shape of `POST /api/decks`. A version your deck does not have (a number that is not a positive whole number, or no `version` at all, included) is `400 invalid_version`; a body that is not a JSON object (`null` included), or a `version` that is not a number, is `400 invalid_request` for any deck. Someone else's deck, even one you may see, and a missing one are the same `404 not_found`, whatever the number. |
| `GET /api/decks/{id}/stats?version=<n>&excludeOwn=1&tz=<minutes>` | The views of your deck: `{"total","days":[{"date","opens"}],"recent":[{"openedAt","version","openedBy"}]}`. `total` counts every opening; `days` are the last 30 days, today last, each `date` (`YYYY-MM-DD` in the offset `tz`, minutes east of UTC from `-720` to `840`, UTC without it) with its `opens`, `0` included; `recent` are the latest 20 openings, the newest first, each with when (`openedAt`, RFC 3339 in UTC), the `version` opened and `openedBy`, the username of the signed-in viewer, left out for anyone else (signed out, a share link's holder, or a user deleted since). How far a view got is not counted, since the pages turned inside the frame are not seen. `version` counts only that version; without it every version is counted. `excludeOwn=1` leaves out your own views. A malformed `version`, `excludeOwn` or `tz`, or a version your deck does not have, is `400 invalid_request`. Anyone else, someone who may see the deck and an admin included, gets the `404 not_found` a missing deck gets, whatever the query. |
| `GET /api/decks/{id}/visibility` | Who besides you may see your deck: `{"level","groups":[{"id","name","source"}]}`. `level` is `private` (only you), `groups` (the members of its groups), `signed_in` (anyone signed in) or `public` (anyone, signed out too); `groups` lists the deck's groups by name for the `groups` level and is `[]` otherwise. Someone else's deck and a missing one are the same `404 not_found`. |
| `PUT /api/decks/{id}/visibility` `{"level","groups":[ids]}` | Sets it and answers `200` with the same shape; it applies from the next request on, to the app, the API and the decks origin. `groups` is only for `groups`, which needs at least one group you are a member of (`GET /api/me/groups`): `400 invalid_groups` otherwise, `400 invalid_visibility` for another level or for groups sent with another level. Someone else's deck and a missing one are the same `404 not_found`, whatever the body. |
| `GET /api/me/groups` | The groups you are a member of, the ones you may share a deck with, by name: `{"groups":[{"id","name","source"}]}`. |
| `GET /api/decks/{id}/links` | The live share links of your deck, newest first: `{"links":[{"id","version","createdAt","expiresAt"}]}`, `version` being the number of the version the link shows or `"latest"`, the times RFC 3339. Expired and revoked links are not listed, and the token is never listed. Someone else's deck and a missing one are the same `404 not_found`. |
| `POST /api/decks/{id}/links` `{"expiresIn","version"}` | Makes a share link to your deck: `201 {"id","version","createdAt","expiresAt","url"}`, with `url` = `PUBLIC_URL/s/<token>`. This is the only time the token is shown. `expiresIn` is in seconds, a whole number from `3600` (1 hour) to `7776000` (90 days), `400 invalid_expiry` otherwise; with no body, `{}`, a `null` body or `"expiresIn": null`, the link lasts `604800` (7 days). `version` is the version the link shows: a version number pins that one (`400 invalid_version` when the deck has no such version), `"latest"` follows the deck's latest version, and without it (or `null`) the link is pinned to the deck's latest version now. A body that is not a JSON object, an `expiresIn` that is not a number, or a `version` that is neither a number nor `"latest"`, is `400 invalid_request` for any deck. Someone else's deck and a missing one are the same `404 not_found`, whatever the numbers. |
| `DELETE /api/decks/{id}/links/{linkId}` | Revokes the link, `204`; the next request with it is refused. An unknown link, one already revoked, or one of another deck is `404 not_found`, as is someone else's deck. An expired link that the hourly sweep has not deleted yet is deleted too, `204`; once swept it is `404 not_found`. |
| `GET /api/shared/{token}` | For whoever holds a link, signed out or in (any session or `Authorization` header is ignored, the answer is the same): `200 {"title","tags","updatedAt","expiresAt","frameUrl","viewKey"}` of the version the link shows, `expiresAt` being the link's. See [Share links](#share-links). |
| `POST /api/views` `{"key"}` | Records one opening of a deck: `key` is the `viewKey` that `GET /api/decks/{id}`, `GET /api/decks/{id}/versions/{n}` or `GET /api/shared/{token}` answered with `frameUrl` (the grant in it). `204`. Signed out or in, with a session or not, it needs no credential but the key; the viewer is the key's: the signed-in user it was issued to, or no one for a share link or a signed-out viewer. A key that is not one, has expired (a minute after it was issued), was already recorded, or whose viewer may no longer see the deck is `404 not_found`; a body that is not such an object is `400 invalid_request`. It passes the write check above, so a page on the decks origin cannot record. Nothing of the request's address or user agent is read or kept. |
| `GET /api/admin/users` | `{"users":[{"id","username","role","source"}]}` |
| `POST /api/admin/users` `{"username","password","role"}` | `201` and the user. `role` is `user` (the default) or `admin`. |
| `DELETE /api/admin/users/{id}` | `204`; the user's sessions end. `409 last_admin` for the only admin. |
| `GET /api/admin/groups` | `{"groups":[{"id","name","source","members":[user]}]}`. `source` is `local` for a group made by an admin and `idp` for one from the SSO provider's `groups` claim. |
| `POST /api/admin/groups` `{"name"}` | `201` and the group. |
| `DELETE /api/admin/groups/{id}` | `204`. |
| `PUT` / `DELETE /api/admin/groups/{id}/members/{userId}` | `204`; both are idempotent. |
| `GET /api/admin/kpis?weeks=<n>` | The operations of the last `n` weeks; see [Usage counts](#usage-counts). |

Deleting a group from the provider or changing its members answers `409 idp_group`; the next SSO sign-in of its members decides them.

The admin routes answer `403 forbidden` to a signed-in user who is not an admin. Invalid input is `400` (`invalid_username`, `invalid_password`,
`invalid_role`, `invalid_group_name`, `invalid_request` for a body that is not JSON), a taken name is `409` (`username_taken`, `group_name_taken`),
and a missing user or group is `404 not_found`. No answer contains a password hash.

The server logs one line per request (`method`, `path`, `status`, `ms`; `/healthz` is not logged) and never logs headers, query strings, bodies, passwords or tokens.
On the app origin, a path with a share link's token is logged without it, as `/s/{token}` or `/api/shared/{token}`, on the request line and on the line of a failed request alike.
A failed SSO sign-in logs one more line, `sso sign-in failed` with its `stage` and a `category` (such as `invalid_state` or `invalid_token`),
and an unexpected failure (category `internal`, such as a database error) logs the error on a line of its own before it;
the authorization code, the ID token and the client secret are never logged.

### Usage counts

slidev-spot counts the operations people and AI clients make, per ISO week, kind of operation and entry point, for the **Usage** tab of the admin screen
and `GET /api/admin/kpis`. A count is all that is stored (the `operation_counts` table): no user, deck ID, title, search words, IP address or user agent.

`GET /api/admin/kpis` is for admins only, with the session cookie or an admin's personal `ssp_` token. A user who is not an admin gets `403 forbidden`,
as on every admin route, and so does an OAuth access token the API takes (one issued without `resource` or for `PUBLIC_URL/api`), an admin's too;
one for `PUBLIC_URL/mcp` alone gets `401 invalid_token`, and signed out it is the `401 unauthenticated` of every signed-out path.
Reading it is not counted.

`weeks` is how many weeks to report, `1` to `52`, `12` without it; anything else (a sign, more than two digits, `0`, `53`, or the parameter twice) is `400 invalid_request`.
The answer has every one of those weeks, the oldest first and the current week last, with zeros for a week when nothing happened:

```json
{"weeks":[{"week":"2026-W03","start":"2026-01-12","decksPublished":1,"decksOpened":2,"operations":4,"aiClientOperationShare":0.75,
  "counts":{"publish":{"screen":0,"cli":1,"mcp":0},"open":{"screen":1,"cli":0,"mcp":1},"search":{"screen":0,"cli":0,"mcp":1},
            "visibility":{"screen":0,"cli":0,"mcp":0},"restore":{"screen":0,"cli":0,"mcp":0},"delete":{"screen":0,"cli":0,"mcp":0}}}]}
```

| Field | What it is |
|---|---|
| `week` | The ISO week in UTC, `YYYY-Www` (the ISO week-numbering year, which can differ from the calendar year around 1 January). |
| `start` | The week's Monday, `YYYY-MM-DD` in UTC; the week runs from Monday 00:00 UTC to the next Monday. |
| `decksPublished` | New decks: the first versions published that week. A new version of a deck is not a new deck. |
| `decksOpened` | Openings of decks, not distinct decks: those recorded by `POST /api/views` (`screen`) and the MCP tool `read_deck` (`mcp`). Reading a deck through the API, the CLI's included, is not an opening. |
| `operations` | Every operation of every kind and entry point that week. |
| `aiClientOperationShare` | The `ai_client_operation_share` KPI: the CLI and MCP operations divided by `operations`, from `0` to `1`; `null` for a week with no operations. |
| `counts` | The operations by kind (`publish`, `open`, `search`, `visibility`, `restore`, `delete`) and entry point (`screen`, `cli`, `mcp`); every pair is there, `0` included. `publish` counts the new decks and their new versions together. |

The entry point comes from the credential the server checked, never from a header or parameter the client chooses:

| Credential | Entry point |
|---|---|
| Anything on `/mcp` (an OAuth access token) | `mcp` |
| An OAuth access token on `/api` | `mcp` |
| A personal `ssp_` token on `/api` (the CLI, a script) | `cli` |
| The session cookie on `/api`, and every opening recorded by `POST /api/views` (the app's deck page and a share link's page; its view key is the credential, so a signed-out viewer of a `public` deck counts too) | `screen` |

An operation is counted once, when it succeeds, right before its `2xx` answer; a refused or failed request is not counted:

| Kind | Route or tool |
|---|---|
| `publish` | `POST /api/decks` (a new deck `201` or a new version `200`; only the first counts in `decksPublished`) |
| `open` | `POST /api/views` (`screen`); the MCP tool `read_deck`, once per call whatever pages it reads |
| `search` | `GET /api/decks` with `q` or `tag` (the CLI's `search` too); the MCP tool `search_decks` |
| `visibility` | `PUT /api/decks/{id}/visibility`, `POST /api/decks/{id}/links`, `DELETE /api/decks/{id}/links/{linkId}`; the MCP tool `set_visibility` |
| `restore` | `POST /api/decks/{id}/rollback` |
| `delete` | `DELETE /api/decks/{id}` (`204`), once per deletion; the entry point is the credential's, as above: `screen` with the session cookie, as the app's **Delete deck** on the deck page sends it, and `cli` with a personal `ssp_` token, as the CLI's `delete` sends it. The CLI's lookup before it asks, and a delete that was refused or not confirmed, count nothing |

The KPIs come only from these counts (the `operation_counts` table), which name no deck: deleting a deck does not lower the figures of the weeks it was published, opened or searched in.

The plain list (`GET /api/decks` without `q` or `tag`), reading a deck or a version (`GET /api/decks/{id}`, `GET /api/decks/{id}/versions/{n}`, `GET /api/shared/{token}`),
the versions, stats, links and visibility lists, and the requests on the decks origin are not counted; an opening counts only through `POST /api/views` or `read_deck`.

Counting is asynchronous and never fails or slows an operation: counting only puts the count in a queue of 1024 in memory, without waiting, and one
writer adds the queue to the database. When the queue is full the count is dropped and the writer logs `usage: operation counts dropped` with how many;
when the database cannot be written it logs `usage: cannot write operation count`. Either way the operation has already succeeded. On shutdown the
server writes what is still queued for up to 3 seconds. The counts are best-effort and may undercount slightly. `GET /api/admin/kpis` waits up to 2 seconds for the counts queued before it, so an operation
made just before is in the answer.

### Share links

A share link lets anyone who has its URL see one deck, signed in or not, whatever the deck's visibility, until the link expires or its owner revokes it.
Only the deck's owner makes, lists and revokes its links (`/api/decks/{id}/links` above, with the session or an API token).
The URL is `PUBLIC_URL/s/<token>`, the token 32 random bytes in base64url; it is shown once, in the answer that makes the link,
and the server keeps only its SHA-256 hash, so a lost URL cannot be shown again, only revoked and replaced by a new link.
A link lasts 7 days unless `expiresIn` says otherwise, from 1 hour to 90 days; it cannot be extended. Revoking it, or its expiry,
refuses the very next request, on the API and on the decks origin, also for frames already open. Expired links are deleted from the database within the hour.

A link shows one version of the deck. By default it is pinned to the version that is the latest when the link is made, and it keeps showing that
version after the deck is published again or rolled back; `"version": n` pins version `n` instead, and `"version": "latest"` makes a link that shows
whatever version is the latest each time it is opened. A pinned link never shows another version: its grant opens only the version it is pinned to
on the decks origin. Links made before links had a version followed the latest; the upgrade that gives them one pins each to the version its deck
has at that moment, the default for a new link, so what they show no longer changes with a publish.

A link is for viewing only: `GET /api/shared/{token}` answers the `title` and `tags` of the version the link shows and when it was published
(`updatedAt`), the link's `expiresAt`, and a `frameUrl` whose grant names that version and the link (not a user) as the viewer (the grant is also `viewKey`, which records the opening anonymously), and nothing more: no deck ID, name or app URL in the reply, no listing, searching, publishing or
changing the deck. The grant in `frameUrl` is signed, not encrypted, so it does carry the deck's ID and its owner's user ID. Holding a link does not open
`GET /api/decks/{id}` or the deck's page in the app. An unknown, expired, revoked or malformed token is the same `404 not_found`,
byte for byte, so a holder cannot tell which.
The page gate serves the app's `index.html` for `/s/<token>` to everyone, signed out too, without looking at the token; the page asks
`GET /api/shared/{token}`. That page shows only the deck: the brand mark, its title, the link's expiry, the frame and its tags (as plain labels, not links to Home),
and nothing else (no user menu, way back, search, list or Share), for a signed-in user too, and asks for no session at all: the app makes no `/api/me` call there.
An unknown, expired or revoked link shows the same "This link has expired, was revoked, or doesn’t exist".

### OAuth for AI agents

slidev-spot is its own OAuth 2.1 authorization server, so an MCP client or another agent can act for a user without a personal token.
A client finds it through the metadata, served signed in or not as JSON with `Cache-Control: public, max-age=300`
(and, like every app path, without CORS: a fetch from a page on another origin is refused):
`GET /.well-known/oauth-authorization-server` (RFC 8414: `issuer` is `PUBLIC_URL` without a trailing slash, the three endpoints below,
`response_types_supported` `["code"]`, `grant_types_supported` `["authorization_code","refresh_token"]`, `code_challenge_methods_supported` `["S256"]`,
`token_endpoint_auth_methods_supported` `["none","client_secret_post","client_secret_basic"]`, `scopes_supported` `["decks"]`), and
`GET /.well-known/oauth-protected-resource` and `/.well-known/oauth-protected-resource/mcp` (RFC 9728: `resource` is `PUBLIC_URL/mcp`,
`authorization_servers` `[PUBLIC_URL]`, `scopes_supported` `["decks"]`, `bearer_methods_supported` `["header"]`). Every other path under `/.well-known` is a plain `404`.

An access token is also taken on `/api` as `Authorization: Bearer ...`, when it was issued without `resource` or for `PUBLIC_URL/api`
(one for `PUBLIC_URL/mcp` alone gets `401 invalid_token`, as an expired or revoked one does). It acts as its user with the rights of a user,
never an admin's, and reaches only `GET` and `POST /api/decks`, everything under `/api/decks/{id}`, `GET /api/me` and `GET /api/me/groups`;
every other `/api` path (tokens, OAuth clients, administration) answers `403 forbidden`. Settings lists the clients the user allowed,
each with a Revoke button, under **MCP clients**, with the MCP server URL (`PUBLIC_URL/mcp`) to copy into a client such as Claude. The endpoints are:

| Endpoint | What it does |
| --- | --- |
| `POST /oauth/register` | Dynamic client registration (RFC 7591), JSON up to 64 KiB, no sign-in. `201` with `client_id`, `client_name`, `redirect_uris`, `grant_types`, `response_types`, `token_endpoint_auth_method` (`none`, `client_secret_post` or the default `client_secret_basic`), and a `client_secret` (shown once, only its hash kept) for a confidential client. `400 invalid_redirect_uri` or `invalid_client_metadata`. A client no user approves is removed after a day. |
| `GET /oauth/authorize` | `response_type=code`, `client_id`, a `redirect_uri` the client registered (compared exactly), `code_challenge` with `code_challenge_method=S256`, and optional `state`, `scope` (only `decks`) and `resource`. An unknown client or redirect URI gets an error page and is never redirected; other errors go back to the redirect URI with `error=` and `state`. Signed out, the browser goes to sign in (to the identity provider when SSO is on) and comes back. Signed in, a consent page in English or Japanese names the client, the user it will act as (with that user's access to decks, never admin rights) and where the browser goes back to. Allow or Deny posts to `/oauth/authorize/decision`, which goes on through `/oauth/authorize/continue` to the redirect URI with `code=` or `error=access_denied`. The request lasts 10 minutes and only the user it was shown to can answer it, once. |
| `POST /oauth/token` | Form-encoded. `grant_type=authorization_code` with `code`, `redirect_uri`, `client_id`, `code_verifier` and optional `resource`, or `grant_type=refresh_token` with `refresh_token`. The client authenticates as it registered: `client_id` alone, or its secret in the form or a Basic header. `{"access_token","token_type":"Bearer","expires_in","refresh_token","scope"}` with `Cache-Control: no-store`; a code works once for 10 minutes, an access token for an hour, a refresh token for 30 days and is replaced at each use. Errors are RFC 6749's (`invalid_grant`, `401 invalid_client`, `unsupported_grant_type`, `invalid_target`, ...). |

Codes, tokens, secrets, states and verifiers are never logged: a refused request logs `oauth request refused` with its `endpoint` and error `category` only.
Expired codes and tokens are deleted within the hour.

### MCP server

To let an AI agent find and read your decks, add the server URL `PUBLIC_URL/mcp` (for example `http://localhost:3000/mcp`) to an MCP client
such as Claude, as a remote (Streamable HTTP) server. Nothing else is configured: the client learns from the first `401` where to sign in
(the OAuth metadata above), registers itself, and opens your browser on slidev-spot's sign-in and consent page; once you allow it,
it acts as you, seeing only the decks you may see, with three tools: `search_decks` (`query`, `tag`), `read_deck` (`deck_id`, `from_page`, `to_page`)
and `set_visibility` (`deck_id`, `level`, `groups`). **Settings → MCP clients** lists every client you allowed; Revoke ends its tokens at once.
The CLI's `--token` takes an access token issued without `resource` or for `PUBLIC_URL/api`, not one for `PUBLIC_URL/mcp` alone (see [Publishing with the CLI](#the-cli)).

`POST /mcp` is an MCP server (Streamable HTTP, protocol 2025-11-25, 2025-06-18 or 2025-03-26) for the OAuth access tokens above,
issued without `resource` or for `PUBLIC_URL/mcp`. Every request needs `Authorization: Bearer <access token>`; no token, a session cookie,
a personal `ssp_` token, a token for `PUBLIC_URL/api` alone, and an expired or revoked one get `401` with
`WWW-Authenticate: Bearer resource_metadata="PUBLIC_URL/.well-known/oauth-protected-resource/mcp", scope="decks"` (plus `error="invalid_token"` when a token was sent).
It is stateless: one JSON reply per request (`application/json`), no `Mcp-Session-Id`, no event stream (`GET` and `DELETE /mcp` are `405`), no batches.
The tools act as the token's user with the rights of a user, under the same visibility rule as the app:

| Tool | Arguments | Answer |
| --- | --- | --- |
| `search_decks` | `query`, `tag` (one of them at least) | Up to 20 `{id, title, tags, url, snippet}` of the decks the user may see, as `GET /api/decks?q=`, and `more` when there are others. |
| `read_deck` | `deck_id`, `from_page`, `to_page` | `{id, title, url, page_count, pages: [{page, url, markdown}]}`, each page's `url` being `PUBLIC_URL/decks/<id>/<n>`. About 100 KB of Markdown at most; `next_from_page` then says where to go on. |
| `set_visibility` | `deck_id`, `level` (`private`, `groups`, `signed_in`, `public`), `groups` (names of the user's own groups; `local:<name>` or `idp:<name>` when two share a name) | `{id, level, groups}`. Only the owner may; an unknown group name gets the list of the user's groups. |

A deck the user may not see and one that does not exist get the same error, byte for byte, in every tool. The log has one `mcp tool call` line
per call with the tool and the user ID only, never the arguments or the token.

### Tokens from the command line

The binary also makes a personal API token without a browser, for a script or an AI agent. It writes to the database in `DATA_DIR`
(default `./data`), or in PostgreSQL when `DATABASE_URL` is set, directly, while the server keeps running, and reads no other variable. In the container:

```sh
docker exec <container> /slidev-spot token create --user admin --name my-agent
```

From a source checkout, after `make build`: `DATA_DIR=./data bin/slidev-spot token create --user admin --name my-agent`.

Standard output is the token and a newline, nothing else, so `T=$(...)` captures it (exit code `0`); the token is shown only there and never logged,
and, as with the Settings screen, only its hash is stored. The token acts as that user.
`--name` labels it in `GET /api/tokens` and on the Settings screen, where the user can revoke it. A local account and an SSO account can have the same name: then add
`--local` or `--sso`. An SSO account exists only after its first sign-in. Every failure is one line on standard error, with exit code `2` for
a wrong command line and `1` otherwise (no such account, an invalid `--name`, no database in `DATA_DIR`, a `DATABASE_URL` that cannot be used or reached).

### How the decks origin serves a deck

The decks origin never sees the app's session. `frameUrl` carries a grant signed with HMAC-SHA256 by a key the server makes on its first start
and keeps in the database, naming the deck, one of its versions, the deck's owner, the viewer and an expiry 60 seconds away.
For a user who asked from the browser, the grant also names that session (by the digest the server stores, from which the cookie cannot be made),
and opens only while the session lives: once they sign out, or the session expires, the decks it opened answer `404` on the decks origin,
so whoever uses the browser next sees none of them; signing in again ends the browser's previous session, as signing out does.
A grant asked for with a token names no session. Grants and decks cookies made before grants named the session no longer open anything:
a deck open across the upgrade needs its page reloaded.
The decks origin serves that version's files, not whatever the deck's latest is when the request comes: a frame opened on one version keeps
showing its pages and assets after the deck is published again or rolled back, as long as its requests carry the grant in their URL or `Referer`
(a request with neither gets the newest version that has the file, see below). `GET /api/decks/{id}` names the
deck's latest version when it is called, and `GET /api/shared/{token}` the version the link shows (the one it is pinned to, or the latest). The viewer is a signed-in user, the holder of a share link
(the link, no user), or no one (a public deck seen signed out, through `GET /api/decks/{id}` with no session). The first request with the grant exchanges it
for an entry of the decks origin's own cookie, `slidev_spot_decks` (`__Host-slidev_spot_decks`, `Secure`, `SameSite=None` and `Partitioned`
when `DECKS_URL` is `https`; `SameSite=Lax` on `http`), `HttpOnly`, which keeps up to 8 deck versions of one viewer and one owner for an hour each, the newest first; opening a version again renews it,
and two versions of one deck are two entries.
A deck of another owner, or one opened as another viewer (another user, signed out, or through a share link: each link is a viewer of its own), replaces them all. Every deck in the cookie is served on the same
origin, so a deck's script can fetch any file the cookie opens; with one owner per cookie, it can only ever reach decks of the person who wrote it,
never another owner's deck opened in the same browser.
On `http` the cookie is `SameSite=Lax`, so `PUBLIC_URL` and `DECKS_URL` must be on the same site there (one host on two ports, as in the `docker run` of the [quick start](../README.md#quick-start));
with different sites, use `https`, and prefer sibling subdomains of one site anyway (see [Configuration](../README.md#configuration)).
`DECKS_URL` has no path: decks are served at the root of their origin.
The grant is the request's `spot_grant` query parameter or, when the request has none, the `spot_grant` of its `Referer`, if that `Referer` is on the decks origin.
The deck's own requests send the frame URL as their `Referer` (the deck is served with `Referrer-Policy: same-origin`), so each frame keeps
getting its own deck version's files after the grant expires, even when two decks, or two versions of one deck, have files of the same path. A request without a grant in its URL or
`Referer` (a font named in a stylesheet, say) gets the file from the newest of those deck versions that has it. A page path without an extension, such as `/3`,
is that version's `index.html`. Signing out of the app does not end these entries; they expire within the hour.
A live grant of another viewer or owner ends the cookie's entries even when its deck is refused (a revoked link, say), so the decks of the viewer who
was there before do not stay open behind it; a refused grant of the same viewer, or an expired one from a stale frame, leaves the cookie as it was.

A deck built with Slidev's default `routerMode: history` turns its pages by changing the path (`/?spot_grant=...` becomes `/2?spot_grant=...`).
Slidev keeps the query while it does that, so the deck keeps its identity. If the address loses the query (a link in the deck to a path without it,
say), the deck's requests carry no grant any more and get the newest deck's files, which belong to another deck when two are open in two tabs.
A deck built with `routerMode: hash` keeps the query on every page (`/?spot_grant=...#/2`).

Every request checks again, by the same rule as the app (the one behind `GET /api/decks/{id}`, see [API](#api)), that the viewer may still see the deck
and that the deck still has the owner the grant names: the user must still exist and the deck's visibility and the user's groups are read fresh, and a share link
must still be live and be a link to that deck. So narrowing a deck's visibility, removing a member from a group, deleting a user, deleting a deck, and revoking a link or its expiry
refuse the very next request, also for frames already open. Cookie entries and grants made before grants named the owner, or the version, open nothing,
and so does a grant of a version the deck does not have. `slides.md` and `slidev.md` are never served.
Anything refused, whether missing (a deck or a version), not visible to the viewer, of another owner, forged, or an expired grant whose deck has no live entry in the cookie, gets the same `404` with no cookie,
except that the `404` for a live grant of another viewer or owner than the cookie's also clears the cookie. That is decided from the signed grant and the cookie alone, before any lookup,
so a missing deck and a hidden one still get the same bytes. Responses carry
`Content-Security-Policy: frame-ancestors` with `PUBLIC_URL`, so only the app can frame a deck, and `Cache-Control: private, no-cache` with an `ETag` of the version's content (a rolled-back version shares it with the version it brought back).

## The CLI

The server hands out its own CLI at `/cli/slidev-spot.tgz`, without sign-in, so `npx` runs the CLI this server serves straight from there
(npx may reuse an older copy until its cache is cleared, see below). In your deck's folder, with a token from Settings (or from [`token create`](#tokens-from-the-command-line)):

```sh
export SLIDEV_SPOT_URL=http://localhost:3000
export SLIDEV_SPOT_TOKEN=<token>
npx http://localhost:3000/cli/slidev-spot.tgz publish .
```

It prints the deck's page in the app (`http://localhost:3000/decks/<id>`), after a line on standard error that names the deck and says whether it made a new deck or a new version of your deck of that name, and which version. The CLI itself needs only Node.js 22 or later: it has no
runtime dependencies, so `npx` fetches only the tarball (publishing without `--prebuilt` also needs Slidev, see below). The CLI is not published to npm, so do not run plain `npx slidev-spot`: `npx` would fetch and run
whatever package has that name on the npm registry, if any. Use the tarball the server serves: it always matches the server. `npx` caches the tarball by its URL; after upgrading the server,
remove that cache entry to get the new CLI (checked with Node.js 24.22.3 on npm 11.19.1 and 10.9.11):

- Where npm has `npm cache npx` (npm 11.19.1 has), run `npm cache npx ls`, which lists the entries with their keys, then `npm cache npx rm <key>` with the key of that URL.
  `rm` needs the key: without one, npm refuses with `EUSAGE`.
- Where it has not (npm 10.9.11 has not), delete `_npx` in the directory `npm config get cache` prints, for example `rm -rf "$(npm config get cache)/_npx"`.
  This removes everything npx has cached, not only the CLI.

The next `npx <server>/cli/slidev-spot.tgz` then fetches the server's current CLI; after an upgrade from 0.2.0 to 0.3.0, its `--help` lists `delete`.

The same CLI also searches your decks, `search [<words>...] [--tag <tag>]` (see [Finding decks](#finding-decks)), and deletes one of them, `delete <deck> [--yes]` (see [Deleting a deck with the CLI](#deleting-a-deck-with-the-cli)).

`publish <dir>` runs `slidev build` in `<dir>` and uploads `<dir>/dist` with `<dir>/slides.md` (see [Publishing decks](#publishing-decks)).
Which `slidev` builds it:

- The deck's own, `<dir>/node_modules/.bin/slidev`, when there is one.
- Otherwise, when `<dir>` has no `package.json` (a bare `slides.md`, which Slidev builds with its global install), the latest `@slidev/cli` and the
  packages of the theme and addons the headmatter names (`theme:`, default `default`; `addons:`), fetched from the npm registry with
  `npx --yes --package @slidev/cli --package <theme> ... -- slidev --version` and then built with the same command ending in `slidev build`. The names map to packages as Slidev maps them (`seriph` is
  `@slidev/theme-seriph`, `penguin` is `slidev-theme-penguin`); a local theme such as `./theme` needs none. The first build fetches them (a minute
  or two); npx caches them after that. Without `--json` the CLI says so on standard error first. npx runs twice so that the npm that installs
  has exited before the build starts from npx's cache: together they would need more memory than a 2 GB machine has free.
- A `<dir>` with a `package.json` but no `node_modules/.bin/slidev` pins its own packages, so it is not built with others: run `npm install` there
  first (`slidev_not_installed`).

The build's output, both of its streams, goes to standard error, and it does not get `SLIDEV_SPOT_TOKEN` in its environment. Options:

| Option | Meaning |
|---|---|
| `--url <url>` | The server (`http://` or `https://`), instead of `SLIDEV_SPOT_URL`. Trailing slashes are dropped. |
| `--token <token>` | The token, instead of `SLIDEV_SPOT_TOKEN`: a personal API token from Settings, or an OAuth access token issued without `resource` or for `PUBLIC_URL/api` (see [OAuth for AI agents](#oauth-for-ai-agents)); one for `PUBLIC_URL/mcp` alone gets `invalid_token`. It is sent only as `Authorization: Bearer` and never printed. |
| `--name <name>` | The deck's name, default the name of `<dir>`. Publishing the same name again adds a new version of that deck. |
| `--prebuilt <dist>` | Upload this already built SPA instead of running `slidev build`. It must have `index.html` at its root. |
| `--tag <tag>` | `search` only: the decks with this tag. `--name` and `--prebuilt` are for `publish` only; the other commands refuse them (`usage`). |
| `-y`, `--yes` | `delete` only: delete without asking. `publish` and `search` refuse it (`usage`). |
| `--json` | Print exactly one JSON object on standard output, whatever happens, and nothing of the CLI's own on standard error. |
| `-h`, `--help` | Show the help (with `--json`: `{"help": "..."}`); so does the command `help`. |

A flag beats its variable, and an empty value counts as not given. Without `--json`, success prints the deck's URL on standard output
(alone, so `URL=$(...)` captures it) and one line on standard error, `slidev-spot: published "<title>" as the new deck <name> (version 1)` or
`slidev-spot: published "<title>" as version <n> of your deck <name>`; a failure prints one line, `slidev-spot: <message>`, on standard error.
With `--json` (`created` is `false` when the publish added a new version to your deck of that name; `version` is the version it made, `1` for a
new deck):

```json
{"id":"3f2a9c1e5b7d4a60","name":"my-talk","title":"My talk","url":"http://localhost:3000/decks/3f2a9c1e5b7d4a60","created":true,"version":1}
{"error":{"code":"invalid_token","message":"http://localhost:3000 refused the token; it may have expired or been revoked: ..."}}
```

The exit code is `0` on success, `2` for a command line it cannot run, and `1` for every other failure. The `code` is one of:

| Exit | Code | When |
|---|---|---|
| 2 | `usage` | No command, an unknown command or option, a missing value, a value for `--json` or `--help`, an option of another command, no `<dir>`, too many arguments, or a `<dir>` with no name (pass `--name`). |
| 2 | `missing_url`, `invalid_url` | No server URL, or one that is not `http://` or `https://`. |
| 2 | `missing_token` | No token. |
| 1 | `missing_slides` | `<dir>` has no `slides.md`. |
| 1 | `slidev_not_installed` | `<dir>` has a `package.json` but no `node_modules/.bin/slidev` (and no `--prebuilt`). |
| 1 | `build_failed` | `slidev build` (or `npx` for a bare `slides.md`) could not start or exited with an error; its output is above. |
| 1 | `missing_index` | The dist has no `index.html` at its root (also the server's code for that). |
| 1 | `invalid_archive` | The dist holds a symbolic link or a special file (also the server's code for an archive it refuses). |
| 1 | `dist_changed` | A file in the dist changed while it was being packed. |
| 1 | `unreadable`, `unwritable` | A file of the deck cannot be read, or the archive cannot be written to the temporary directory (`TMPDIR`). |
| 1 | `unreachable` | No answer from the server. |
| 1 | `unexpected_response` | An answer that is not a slidev-spot server's, a redirect included (it is not followed), or a publish answer without the deck's `version` (a server from before versions). |
| 1 | the server's code | The server refused the upload: `invalid_token`, `unauthenticated`, `invalid_name`, `forbidden`, `missing_slides`, `too_large`, `invalid_request`, `internal` and any other code of the [API](#api), passed on as it is. |
| 1 | `internal` | Anything else that went wrong in the CLI; its message is the JavaScript error as it is, in English. |

The messages are in Japanese when the first non-empty of `LC_ALL`, `LC_MESSAGES` and `LANG` starts with `ja` (such as `ja_JP.UTF-8`), and in
English otherwise; with none of them set, the locale Node.js reports decides. The codes and the JSON keys do not change with the language.

### Deleting a deck with the CLI

`delete <deck>` deletes one of your decks with all its versions, share links and views, as [`DELETE /api/decks/{id}`](#api) does; it cannot be undone.
`<deck>` is the deck's id (16 characters, `0-9` and `a-f`) (as their `--json` output gives it) or the address of its page as `publish` and `search` print it, `<url>/decks/<id>`
(a trailing slash allowed, no query or fragment). Only the id is taken from the address: its host is not checked, and the request goes to the server
of `--url` or `SLIDEV_SPOT_URL`, which may differ from `PUBLIC_URL` behind a proxy.

```sh
npx http://localhost:3000/cli/slidev-spot.tgz delete 3f2a9c1e5b7d4a60
npx http://localhost:3000/cli/slidev-spot.tgz delete http://localhost:3000/decks/3f2a9c1e5b7d4a60 --yes --json
```

Without `--yes` it asks first, and it asks only on a terminal: when standard input and standard error are both terminals and `--json` is not given.
It then looks the deck up (`GET /api/decks/{id}`) and asks on standard error, naming the deck:

```text
slidev-spot: delete "My talk" (3f2a9c1e5b7d4a60) with all its versions, share links and views? This cannot be undone. [y/N]
```

Only the answer `y` or `yes` (in any case, spaces around it ignored) deletes. Any other answer, an empty line, or the end of the input (Ctrl-D, Ctrl-C)
deletes nothing and fails with `not_confirmed`. `--yes` (`-y`) asks nothing and sends the `DELETE` at once: this is the way for agents and scripts.
`--json` never asks: with no terminal, or with `--json`, a `delete` without `--yes` fails with `usage` before it sends any request.

Without `--json`, success prints one line on standard error, `slidev-spot: deleted the deck <id> with all its versions, share links and views`,
and the id alone on standard output. With `--json` it prints exactly one object, the same error object as `publish` on a failure:

```json
{"id":"3f2a9c1e5b7d4a60","deleted":true}
{"error":{"code":"not_found","message":"http://localhost:3000 has no deck 3f2a9c1e5b7d4a60 of yours: check the id or the address (only a deck's owner can delete it)"}}
```

The exit codes are those of `publish`, and the `code` is one of:

| Exit | Code | When |
|---|---|---|
| 2 | `usage` | No deck, more than one, an argument that is neither a deck id nor the address of a deck's page, an option of another command, or no `--yes` without a terminal or with `--json`. |
| 2 | `missing_url`, `invalid_url`, `missing_token` | As for `publish`. |
| 1 | `not_confirmed` | On the terminal, the answer was not `y` or `yes`. Nothing was deleted. |
| 1 | `not_found` | No such deck, or a deck that is not yours, an admin's request included: the two are the same answer, on the lookup before the question too. |
| 1 | `forbidden` | The token is an OAuth access token, which may not delete: use a personal API token from Settings (or [`token create`](#tokens-from-the-command-line)). |
| 1 | `invalid_token`, `unauthenticated` | The server refused the token; it may have expired or been revoked. |
| 1 | `unreachable` | No answer from the server. |
| 1 | `unexpected_response` | An answer that is neither a success (`204`, or a `200` the CLI also takes) nor a slidev-spot server's error, a redirect included (it is not followed). |
| 1 | the server's code | Any other code the server answers with, such as `internal`, passed on as it is. |
| 1 | `internal` | Anything else that went wrong in the CLI. |

## Publishing decks

A deck is the SPA you built with `slidev build` and its `slides.md`. Send them as `multipart/form-data` to `POST /api/decks` with three fields,
in any order: `name` (1-64 characters, no control characters; one deck per name for each user), `slides` (the `slides.md` file, up to 10 MiB)
and `dist` (a gzip-compressed tar of the build output with `index.html` at its root; plain files and directories only). The [CLI](#the-cli) does this for you; by hand, with a token:

```sh
tar -czf dist.tgz -C dist .
curl -H "Authorization: Bearer $T" -F name=my-talk -F slides=@slides.md -F dist=@dist.tgz http://localhost:3000/api/decks
```

The title is the `title:` in the headmatter of `slides.md`, else its first `#` heading, else the name. Publishing the same name again keeps the
deck's `id` and adds a new version: the deck shows the new files, and every earlier version stays as it was uploaded, with its own files, numbered
`1`, `2`, `3`, ... in the order published. The `dist` streams into `DATA_DIR/decks` as it arrives, and `slides.md` is read into memory (it is at most 10 MiB) for its title and written there too; both are kept byte for byte, and nothing goes to `/tmp`
(see [Where the data lives](#where-the-data-lives)).
With the session cookie instead of a token, the request must carry an `Origin` (or `Referer`) on `PUBLIC_URL`'s origin, else `403 forbidden`.

The decks you may see (your own, and those shared with you by their visibility) show on the home page as cards, the newest first; a card opens `/decks/<id>`, which frames the deck from the decks origin with a fresh
`frameUrl` on every visit. Focus moves into the deck when it loads, so the arrow keys, Space and Page Up/Down turn its slides, and **Full screen**
shows the frame alone. The frame is sandboxed to scripts on its own origin (no popups, forms or top navigation), and may use full screen and a screen wake lock (Slidev keeps the screen on while it presents).
Each visit, of a deck's page or a share link's, records one view (`POST /api/views`, the owner's own visits included), without holding the deck back; a view that cannot be recorded changes nothing on the page. A view is the opening only, with no page: a built Slidev SPA tells the page around it nothing of the pages turned inside the frame, and slidev-spot does not change the SPA.
On your own deck, below the deck, **Views** shows what `GET /api/decks/{id}/stats` answers, for every version or the one you choose, with or without your own views: how many times the deck was opened, the opens of each of the last 30 days (your local days), and **Recent opens**, the latest 20, each with who opened it (a signed-in viewer's username; someone signed out, with a share link, or a user deleted since is not named), when, and which version. It shows no chart of how far viewers got, since that is not counted. Nobody else sees the panel.
On your own deck the page also has **Share**, which opens a dialog: who may see the deck (the four levels of
`PUT /api/decks/{id}/visibility`, with a checkbox for each of your groups for `groups`, and for any group the deck is still shared with that you have since left, so it can be unticked), and its share links. **Create link** makes one that shows
**This version (N)**, the version on the page (the default), or **Always the latest**, which follows the deck's latest version (on an older version's page it names the latest number now),
and lasts 1 hour, 1 day, 7 days (the default), 30 days or 90 days, and shows its URL once, in a read-only field with **Copy**, until the dialog closes; the live
links are listed with when each expires and what each shows (**Version N** or **Latest version**), and each can be revoked. From the home page a copied link is four actions away: the deck's card, Share, Create link, Copy.
Below the deck, **Versions** lists its versions, the newest first, each with when it was published, by whom (signed out, no one is named), which version a rollback brought back, and a **Latest** mark; each row opens `/decks/<id>/versions/<n>`,
the same page with that version framed. A version that is not the latest says so, with a link to the latest, and on your own deck **Restore this version** (pressed twice: it asks first) brings it back
as a new latest version, as `POST /api/decks/{id}/rollback` does, and opens `/decks/<id>` at it.
On your own deck the page also has **Delete deck**, which opens a dialog naming the deck; **Delete for good** sends `DELETE /api/decks/{id}`, which removes every version, share link and view count and can't be undone, and then opens the home page. Nobody else sees the button. While the request is in flight the dialog stays open; a `404` (the deck already gone, from another tab say) counts as deleted, and any other failure says so in the dialog so it can be tried again.
With no decks yet, the home page shows the three lines that publish one with the CLI (see [Publishing with the CLI](#the-cli)), with links to Settings for a token and to that section; Settings shows the same lines under **Publish from your terminal**.

Errors: `400 invalid_request` (not multipart, a cut-off body, no `name`, a field sent twice), `400 invalid_name`, `400 missing_slides` (no `slides`),
`400 missing_index` (no `dist`, or no `index.html` in it), `400 invalid_archive` (not a gzip tar, or an unsafe path, link or special file),
and `413 too_large` (a body over 200 MB, that is 200,000,000 bytes; `slides.md` over 10 MiB; or a `dist` that unpacks to more than 200,000,000 bytes or 50,000 entries).

## Finding decks

The search box on the home page (press `/` to reach it) finds decks by the words in their title, the text of their `slides.md`
(everything after the headmatter, speaker notes included) and their tags. Each word matches as a substring, so a part of a word or of a
Japanese phrase works as well as a whole one: `導入` finds `導入のご提案`, and `cach` finds `Cache`. ASCII letters match in either case.
Words are separated by spaces (the Japanese full-width space too), and a deck is found only when every word occurs in it, in any of the three.
A search uses at most 8 words and 200 characters for all of them together: words past that are ignored, and the word that crosses it is cut.
Decks whose title matches come first, then the latest updated. A result whose slides.md text contains a word shows the text around the first such match,
as a reader sees it: slide separators, code fences, Slidev slot lines, HTML and Vue tags, the heading, list and quote markers, link and image addresses, `**`, `__` and backticks are left out (single `*` and `_` stay), while the words of headings, lists, code and speaker notes stay.
A deck found only by its title, its tags or a word in that markup (a class name, say) shows none.
The words are kept in the address (`/?q=...`), so a search can be bookmarked or sent to a colleague, who sees only the decks visible to them.

The [CLI](#the-cli) searches the same way, with the same `SLIDEV_SPOT_URL` and token (or `--url` and `--token`) as `publish`:

```sh
npx http://localhost:3000/cli/slidev-spot.tgz search 導入 --tag sales
```

`search [<words>...] [--tag <tag>]` sends the words, joined by spaces, as `q` and the tag as `tag` to `GET /api/decks`. It prints, for each deck found, its title
with its tags in brackets, then indented the address of its page and the snippet, with a blank line between decks; with no words and no tag it lists
all the decks you may see, the latest updated first. When nothing is found, standard output stays empty, standard error says `no decks match` (or `no decks yet`)
and the exit code is still `0`. With `--json` it prints one object, `{"decks":[{"id","name","title","tags","url","snippet"}]}` (`snippet` only when the
server gave one; `{"decks":[]}` when nothing is found). Failures are reported as for `publish`: exit `2` for the command line, `1` with one error line
(or one `{"error":...}` object) otherwise, such as `invalid_token`, `invalid_request` (a search over 1024 bytes), `unreachable` or `unexpected_response`.

Tags come from the `tags:` list of the headmatter, written either way YAML allows:

```yaml
---
tags: [sales, Proposal, 営業]
---
```

Each tag is trimmed, its ASCII letters are lower-cased (`Proposal` becomes `proposal`; `営業` stays as it is) and it is cut to 64 characters; a deck keeps up to 20 tags.
A deck's tags show on its card and on its page; a tag opens `/?tag=<tag>`, the decks with that tag, and can be combined with the search box.
Publishing a deck again replaces its text and tags in the index at once.

The index is a table in the same database: in SQLite an FTS5 table with the trigram tokenizer, built into the binary, and in PostgreSQL a table with
`pg_trgm` GIN indexes. No external search engine runs, and both give the same results. A search reads only the decks you can see, so another user's deck leaves no trace in the results:
a word that only their deck contains gives the same empty answer as a word no deck contains. Decks published before search existed are indexed
from their stored `slides.md` when the server starts after the upgrade (the log says `indexed decks`); nothing has to be published again.

## Where the data lives

By default, everything slidev-spot keeps is in `DATA_DIR`, so that one directory (the `/data` volume in the image) is the whole backup:

```text
DATA_DIR/
  slidev-spot.db               SQLite: users, groups, sessions, token hashes, decks, the grant key and the usage counts
  slidev-spot.db-wal, -shm     SQLite's write-ahead log, while the server runs
  decks/
    <deck id>/<content id>/    one directory for each version of the deck
      slides.md                as it was uploaded
      dist/                    the unpacked build that the decks origin serves
    .staging/<random>/         an upload being written
```

A publish writes the files to `.staging` and moves them into place as a new `<content id>` once they are complete; the earlier versions' content
stays beside it, so a deck being published again serves its previous files until the new ones are in place. Decks stored before versions existed
become their version 1 when the server starts after the upgrade. On start, before it listens, the server removes whatever
is left in `.staging` and any content no version in the database names (from a crash in the middle of a publish, or files a deck's delete could not remove), and logs `removed leftover deck files` when there was some.
Deleting a deck (`DELETE /api/decks/{id}`) removes its rows first and then its `decks/<deck id>/` files; when removing the files fails, the deck is gone all the same and the next start removes them.

With `DATABASE_URL`, the tables of `slidev-spot.db` are in that PostgreSQL database instead (a `schema_migrations` table records which migrations ran).
With the `S3_*` variables, each version's files are the objects `decks/<deck id>/<content id>/slides.md` and `decks/<deck id>/<content id>/dist/...`
in the bucket, and only `.staging` stays in `DATA_DIR`. The cleanup on start then removes the leftover objects in the bucket.
The backup is then the database and the bucket.

## Development

Requires Go (see `go.mod`) and Node.js 24.15+ or 26+, the ranges that jsdom and vitest accept (22.22.2+ also works). The image builds the UI with Node 26 LTS.

What each CI job checks, how to run it locally and the rules for tests are in [CONTRIBUTING.md](../CONTRIBUTING.md) (English and 日本語). How a release boots its image and runs the smoke check before anything is pushed, and how to run that check yourself, is in its [Releases](../CONTRIBUTING.md#releases) section.

| Target | What it does |
|---|---|
| `make deps` | Downloads the Go modules and installs the UI, CLI and test tool (`test/e2e`) packages (`npm ci` in `ui`, `cli` and `test/e2e`). When npm's cache is not writable (a root-owned `~/.npm`), the Makefile keeps its own cache in `.cache/npm`, and `make deps` also sets `cache=~/.cache/npm` in npm's user config (`~/.npmrc` unless `NPM_CONFIG_USERCONFIG` names another file) so that `npx` works outside make. |
| `make test` | `go vet` (also with `-tags integration`), Go unit tests, the UI, CLI and `test/e2e` type checks and their unit tests. With `TEST_REPORT_DIR=<dir>`, the runners also write `go.jsonl`, `ui.json` and `cli.xml` reports there. |
| `make test-timed` | Runs `make test` with reports in `.cache/unit-report`, prints its 10 slowest tests (fewer when fewer ran) and `make test took Ns (budget Bs)` (both also appended to `$GITHUB_STEP_SUMMARY` when set), and fails when a test failed, the report could not be made, or `make test` took longer than `UNIT_BUDGET_SECONDS` (default 120). |
| `make build` | Builds the UI into `internal/web/dist`, the CLI into `cli/dist` and packs it with `npm pack` into `internal/web/cli/slidev-spot.tgz`, then the binary `bin/slidev-spot` with both embedded, with the same flags as the image (`CGO_ENABLED=0 -trimpath -ldflags='-s -w'`). |
| `make run` | Builds, then runs `bin/slidev-spot` with the current environment. |
| `make test-integration` | Builds, then starts the binary on free ports with an empty data directory and checks it over HTTP, once per combination of store and deck files: SQLite and the data directory always; PostgreSQL, each start in a fresh database, when `TEST_DATABASE_URL` is set; a fresh S3 bucket per start when `TEST_S3_ENDPOINT`, `TEST_S3_ACCESS_KEY_ID` and `TEST_S3_SECRET_ACCESS_KEY` are set; and PostgreSQL with S3 when both are. With them it also runs the PostgreSQL store's and the S3 deck files' own tests. Each run is labelled and timed; any failure fails the target. The variables select the backends: leave one out to skip its combinations. To run a single combination, build once and pick it with `INTEGRATION_DB` (`sqlite` or `postgres`) and `INTEGRATION_FILES` (`volume` or `s3`): `make build && INTEGRATION_DB=postgres INTEGRATION_FILES=s3 go test -count=1 -tags integration ./test/integration/...`. See [CONTRIBUTING.md](../CONTRIBUTING.md#run-them-locally) for what the servers need. |
| `make e2e` | The end-to-end tests: builds the product, starts a test OIDC provider and the product with SSO pointed at it, and runs `test/e2e/suite/*.test.ts` in Chrome and over HTTP (see [End-to-end tests](#end-to-end-tests)). `E2E_TARGET=image` (default) uses the Docker image, `E2E_TARGET=binary` uses `bin/slidev-spot` without docker. `E2E_SKIP_BUILD=1` uses the image or binary already built instead of building it. |
| `make readme-assets` | Captures the screenshots for the README: builds the product, starts it fresh with the test OIDC provider and sample data only (users, a group, the three committed Slidev builds published with the served CLI, versions, visibility, a share link and opens), and captures every screen in English and Japanese, light and dark, in Chrome, into `docs/assets/<screen>-<lang>-<theme>.webp`. Then it records the animated demo in each language on another fresh product: the served CLI publishes a deck from a terminal (the real command, output and pauses, drawn line by line), and the app shows it, opens it and turns two slides, into `docs/assets/demo-<lang>.webp`. It fails when a frame would show a password, token or client secret, a still is over 500 KB, or a demo is over 5 MB or 15 s. `bin/slidev-spot` by default; `E2E_TARGET=image` uses the Docker image; `E2E_SKIP_BUILD=1` skips the build. |
| `make storybook` | Builds the component catalogue into `ui/storybook-static`. |
| `make smoke` | Checks a running product from the outside (`test/e2e/tools/smoke.ts`): the UI on `SMOKE_APP_URL` (default `http://localhost:3000`, the product's `PUBLIC_URL` origin; a signed-out `/` answers 302 to `/signin`, which the check follows once, on that origin only), the admin's sign-in as `ADMIN_USERNAME` (default `admin`) with `ADMIN_PASSWORD`, both from the environment, a token that lists decks and publishes the `onboarding` test deck, and that deck on `SMOKE_DECKS_URL` (default `http://localhost:3001`, its `DECKS_URL` origin); then it deletes the deck, the token and the session. It prints one `smoke: ok` line per step, or exits 1 with one `smoke: <step>: <reason>` line on stderr, which never holds the password, the cookie, the token or the grant. |
| `make image-check` | Builds the Docker image `slidev-spot:local` (not with `E2E_SKIP_BUILD=1`, which checks the one already built) and checks it from the outside (`test/e2e/tools/release-image-check.sh <image>`): it runs the image as the README's Quick start does, on `127.0.0.1` only, port `CHECK_APP_PORT` (default `3000`) for the app and `CHECK_DECKS_PORT` (default `3001`) for the decks origin, with `PUBLIC_URL` and `DECKS_URL` on `localhost`, a fresh volume and the admin `admin` with a password it generates (passed to docker and the smoke check in the environment only, never printed, except on GitHub Actions in the `::add-mask::` line that masks it first), waits up to `CHECK_HEALTH_TIMEOUT` seconds (default `90`) for `/healthz`, runs `make smoke`'s check against it and removes the container and the volume again, printing the container's log first when it failed. Each failure of the script's own is one `release-image-check: <reason>` line on stderr, such as a missing image; when docker is not reachable, `make image-check` stops before building with one `image-check: docker is not reachable ...` line (and make's `Error 1` line after it). |
| `make image-size` | Prints one line: `<N>MB image` (the image size) when docker can build the Dockerfile, otherwise `<N>MB contents` (the size of `bin/slidev-spot`, about everything the image adds to its base). With `E2E_SKIP_BUILD=1` it measures the existing `slidev-spot:local` without building it (and fails without docker or that image). MB is 10^6 bytes. |

### End-to-end tests

`make e2e` runs `test/e2e/harness/run.ts`, which checks the product from the outside, the way people and agents use it:

1. It builds the product: `docker build -t slidev-spot:local .` with `E2E_TARGET=image` (the default), or `make build` with `E2E_TARGET=binary`.
   With `E2E_SKIP_BUILD=1` it uses the `slidev-spot:local` image or the `bin/slidev-spot` already there and stops when there is none.
   With `E2E_TARGET=image` it first checks `docker info` and stops at once, naming `E2E_TARGET=binary`, when docker is not reachable.
2. It starts a test OpenID Connect provider (`test/e2e/harness/idp.ts`, Node.js only): discovery, authorize (with `login_hint` for a sign-in
   over plain HTTP, otherwise a page with a **Sign in as &lt;name&gt;** button per user), token (checks the client secret and PKCE `S256`) and JWKS,
   with an RS256 key made at start. Its users are aiko (group `sales`), ben (`engineering`) and chika (both).
   With the image it listens on all interfaces (`0.0.0.0`) while the run lasts and its issuer is the docker bridge gateway (such as
   `http://172.17.0.1:<port>`), which the browser and the container both reach on a Linux docker host (as in CI; with Docker Desktop the gateway
   is inside its VM, so use `E2E_TARGET=binary` there); with the binary it is on `127.0.0.1`.
3. It starts the product (`test/e2e/harness/launch.ts`) with a new admin and the provider as its `OIDC_*` settings: with the image as in [the quick start](../README.md#quick-start)
   (`docker run -d -p 127.0.0.1:3000:3000 -p 127.0.0.1:3001:3001 -v <new volume>:/data -e ADMIN_USERNAME -e ADMIN_PASSWORD -e OIDC_...`, so the tests use
   `http://localhost:3000` and `:3001`, which must be free), and with the binary on free ports and a new `DATA_DIR` (the `OIDC_*` of the
   environment are replaced). It waits for `GET /healthz` to answer `200`.
4. It runs each `test/e2e/suite/*.test.ts` with `node --test`. The tests get the URLs, the admin and a way to make an API token
   (`token create` through `docker exec` or the binary) from `harness/context.ts`, and browser tests use `browserTest` from `harness/browser.ts`.
   `harness/product.ts` has what the feature tests share: API calls with a token or a session cookie, new users and tokens (also revoked
   ones), signing a browser in, publishing, the test decks, the CLI the product serves (`npx <app>/cli/slidev-spot.tgz`: `cli` with pipes and
   optional environment changes, where `undefined` removes a variable such as `LC_ALL`, and `cliOnTerminal` on a pseudo-terminal through
   python3's `pty` module (`harness/terminal.ts`), which types the answer only once `[y/N]` shows and closes input when no question shows
   in time), `oauthToken` (an OAuth access token of a member through the product's own OAuth, as an MCP client gets one: PKCE, scope `decks`,
   no `resource`), `mcp` (a tool call on `/mcp`: `initialize`, `notifications/initialized`, `tools/call`) and `readData`
   (the product's `DATA_DIR` to read: the directory itself with the binary, a `docker cp` of `/data` with the image), all bound to the
   product of the run, and `helpersFor` gives the same for a product a test starts itself with `launch` from `harness/launch.ts`.
   `harness/leak.ts` looks for a deck's secrets in an answer or a page. There is a file per shipped feature:

   | File | What it checks |
   |---|---|
   | `smoke.test.ts` | `/healthz`, the admin signing in on the sign-in screen and with `POST /api/session`, a wrong password |
   | `auth.test.ts` | Sign-out ending the session, `/signin?next=` and back, SSO through the test IdP (`/api/me` has `source` `sso`, the IdP's groups show for the admin) |
   | `tokens.test.ts` | A token made on `/settings` (shown once, works as Bearer), with `POST /api/tokens` (revoked: `401 invalid_token`), with the binary's `token create` |
   | `publish.test.ts` | The CLI's `publish <dir> --prebuilt <dist>` (the deck's URL alone on stdout, `published ... as the new deck ... (version 1)` on stderr, the deck in `GET /api/decks`, `as version 2 of your deck` the second time), `POST /api/decks` 201 and 200 |
   | `view.test.ts` | `/decks/<id>` framing the decks origin with the deck's content visible inside the frame, timed as `deck_open_seconds` |
   | `stats.test.ts` | The views of the real sales-pitch build: two signed-in users open `/decks/<id>` and `/decks/<id>/3` and press `ArrowRight` inside the frame, and someone signed out opens a share link. The owner's `GET /api/decks/{id}/stats` counts 3 opens and lists them newest first, the two users by username and the share-link one with no name (and no `pages`: the pages turned to inside the frame are not seen), and the panel on the owner's deck page shows the same opens, with and without the owner's own view, and no drop-off chart; the share-link view is stored with no user; a signed-in user who may see the deck gets the missing-deck `404` for the stats and no panel; the stored `slides.md` and `dist` files keep their SHA-256 |
   | `delete.test.ts` | In Chrome with the sales-pitch build: a member who may see the deck but does not own it has no delete control; the owner's **Delete deck** names the deck in its dialog, one **Delete for good** sends one `DELETE` and opens the deck list without the deck, and the API answers `404` as for a deck that never existed; a frame of the deck already open in another tab gets, on its next navigation, the same `404` and body as the frame of a revoked share link; the deleted deck's share link page says what an unknown link's page says; the admin's usage counts the delete once for `screen`; no page logs a console error apart from the deck's own and the `404`s asked for; the control and its dialog are saved in English and Japanese, light and dark, as `out/screenshots/delete-<lang>-<theme>-{control,confirm}.png`. Then the CLI's `delete <id> --yes --json` on a deck the member published with the CLI (`{"id","deleted":true}` alone on stdout, nothing on stderr; then `GET /api/decks/<id>` is the same `404 not_found` as a random id, the deck is not in `GET /api/decks`, the admin's `GET /api/admin/kpis` counts one more `delete` for `cli`, a second delete is `not_found`); another member's `delete` of that deck gives the same output as for a random id (with the id swapped) and the deck still opens for its owner; `delete <id>` without `--yes` and with no terminal exits `2` (with `--json` the error code is `usage`) and deletes nothing |
   | `cli-delete.test.ts` | The CLI's `delete` on a copy of `fixtures/onboarding` whose title and text carry a marker word of its own. Before the delete the owner sees the deck through `GET /api/decks/<id>`, a share link's `GET /api/shared/<token>`, the decks origin (the deck's `index.html` from the `frameUrl` of the API and of the share link, and from the decks cookie the first one sets) and MCP (`search_decks` for the marker finds it alone, `read_deck` has its text); `delete <id> --yes` and `delete <app>/decks/<id> --yes` exit `0` (the id on stdout, `deleted the deck ...` on stderr) and afterwards `GET /api/decks/<id>` is a random id's answer, `GET /api/decks` does not list it, the share link is an unknown link's answer, each decks-origin request is exactly the same request's answer for a random id (the grant's deck id swapped: one `404` without a cookie) and the decks origin's `/` with the owner's decks cookie is the answer without a cookie, `search_decks` for the marker or the title names neither the id, the title nor the marker, and `read_deck` is a random id's answer. Another member's `delete` of the deck, in text and with `--json`, exits `1` with exactly a random id's output (the id swapped; `not_found`) and the deck stays. The owner's OAuth access token gets one byte-identical `403 forbidden` from `DELETE /api/decks/<id>` for an own, another's and a random id, and the CLI, which sends the token as it is, the same `refused to delete` output for the three: the server's `403` reaching the user, not a refusal before sending; nothing is deleted. On a pseudo-terminal `delete <id>` asks `delete "<title>" (<id>) with all its versions, share links and views? This cannot be undone. [y/N]`: `n` exits `1` with `nothing was deleted` and the deck stays, `y` exits `0` with the done message and the deck is `404`. Without a terminal and without `--yes`, `delete <id>` and `delete <id> --json` exit `2` with the `delete_needs_yes` message (`usage` in JSON), ask nothing, and the deck stays. The question, `n`, `y`, not found, the needs-yes refusal and the OAuth refusal are checked word for word with `LANG=ja_JP.UTF-8` (none of the six English messages of `cli/src/i18n.ts` those cases make, whole, with the same address, title and id, in the Japanese output) and with `LANG=en_US.UTF-8`, against `cli/src/i18n.ts`'s strings written out in the test. The admin's `delete` counts of `GET /api/admin/kpis`, summed over the weeks, do not move for not found, the OAuth `403`, no terminal and the answer `n`, and one `delete <id> --yes` with an `ssp_` token adds exactly `1` to `cli` (exact, since `harness/run.ts` runs the suite files one after another and `node:test` a file's tests one at a time). The delete by id (with every answer before and after it), the other member's runs, the terminal and language runs (command, exit status, output) and the counts before and after are printed in the e2e log |
   | `search.test.ts` | Japanese substrings and English parts of words, and tags, on the home page (`/?q=`, `/?tag=`), in `GET /api/decks` with snippets and with the CLI's `search` |
   | `permissions.test.ts` | The permission matrix: user B's deck with a unique title, word, tag and file, tried every way in by user A with a cookie or a token, signed out and with a revoked token: the home page, `/?q=`, `/?tag=`, `/decks/<id>`; `GET /api/decks`, `?q=`, `?tag=`, `/api/decks/<id>`; the CLI's `search` (the callers without a cookie); the decks origin with the caller's credentials alone (nothing, the app's session cookie or a Bearer token), with A's decks cookie and with a forged or expired `spot_grant`. Nothing shows the deck's title, word, tag, name or id (except what the caller sent); a request naming the deck (its word, tag or id) answers as the same request about a value no deck has, and the decks origin answers every one with the `404` of a missing deck and no `Set-Cookie`. The rows are data (way in, caller, check), so a new way in is a new row; a failure names both |
   | `isolation.test.ts` | A deck's JavaScript (`fixtures/probe`) fetching the app's `/api/me` and `/api/decks` with credentials fails and the app answers `403` (seen in Chrome's network log), its `document.cookie` has no session cookie; the decks origin answers a valid session cookie as a missing deck and never sets it; and on a second product it starts with `DECKS_URL` on `127.0.0.1` while `PUBLIC_URL` is on `localhost`, no request to the decks origin carries the session cookie |

   Each test makes its own local users and decks with new names (only the SSO test uses one of the IdP's fixed users), so the tests do not
   depend on their order, and waits by polling with a deadline, never by sleeping. The decks are the handmade ones in `test/e2e/fixtures/` and the real Slidev build of the sales-pitch deck that is committed
   under `.formica` (`git ls-files`), decoded into a temporary directory.
5. It writes `test/e2e/out/`: `measurements.json` (`startup_seconds` from launch to the first `200` of `/healthz`, `deck_open_seconds` from
   navigating to `/decks/<id>` until the deck's content is visible in its frame, `image_size` from
   `make -s image-size` as `image` or `contents` (with the binary: the size of `bin/slidev-spot` as `contents`), the test counts, the failures),
   `summary.md` (also appended to `$GITHUB_STEP_SUMMARY` when set), `product.log` (the product's log, from `docker logs` with the image),
   `product-decks-host.log` (the second product's, of `isolation.test.ts`), `launched.jsonl` (what was started, see below) and
   `screenshots/<test>.png` of every browser test that failed.

It never retries, always removes what it started (the container and volume, or the process and `DATA_DIR`; whatever a test file started and
left behind, such as when the file was stopped, is in `out/launched.jsonl` and removed at the end), and exits non-zero when a test failed
or the product did not build or start. On `Ctrl-C` (or `SIGTERM`) it stops the running step, cleans up and still writes `out/`; a second one exits at once, without removing anything.

The browser is a Chrome already on the machine: `CHROME_PATH`, else `/usr/bin/google-chrome`, `/usr/bin/chromium` and the other usual places.
Without one, `npx playwright-core install chromium` in `test/e2e` (optional) installs a Chromium that playwright-core then uses.
`make deps` installs the package (`npm ci --prefix test/e2e`).

In CI (`.github/workflows/ci.yml`), the `e2e` job runs next to `unit` and `integration`: it builds the image once with
`docker/build-push-action` (`load: true`, tagged `slidev-spot:local`, never pushed, layers in the GitHub Actions cache), then runs
`make e2e` with `E2E_TARGET=image`, `E2E_SKIP_BUILD=1` and the runner's Chrome (`CHROME_PATH=/usr/bin/google-chrome`). The job summary
shows `summary.md`; `measurements.json` is uploaded as the artifact `measurements` on every run, and when the job fails the logs
(`out/*.log`) and `out/screenshots/` as `e2e-failure`. The workflow only has `contents: read`: the cache is reached with the runner's own
cache token, not `GITHUB_TOKEN`.

## Dependencies and licenses

slidev-spot is licensed under the Apache License 2.0 (see [`LICENSE`](../LICENSE)).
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
| github.com/jackc/pgx/v5 | v5.13.0 | MIT (the PostgreSQL driver, used with `DATABASE_URL`) |
| github.com/jackc/pgpassfile | v1.0.0 | MIT |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | MIT |
| github.com/jackc/puddle/v2 | v2.2.3 | MIT |
| github.com/minio/minio-go/v7 | v7.4.1 | Apache-2.0 (the S3 client, used with `S3_ENDPOINT`) |
| github.com/minio/crc64nvme | v1.1.1 | Apache-2.0 |
| github.com/minio/md5-simd | v1.1.2 | Apache-2.0 |
| github.com/cespare/xxhash/v2 | v2.3.0 | MIT |
| github.com/klauspost/compress | v1.19.2 | BSD-3-Clause and Apache-2.0 |
| github.com/klauspost/cpuid/v2 | v2.4.0 | MIT |
| github.com/klauspost/crc32 | v1.3.0 | BSD-3-Clause |
| github.com/philhofer/fwd | v1.2.0 | MIT |
| github.com/rs/xid | v1.6.0 | MIT |
| github.com/tinylib/msgp | v1.6.4 | MIT |
| github.com/zeebo/xxh3 | v1.1.0 | BSD-2-Clause |
| go.yaml.in/yaml/v3 | v3.0.5 | MIT and Apache-2.0 |
| golang.org/x/net | v0.62.0 | BSD-3-Clause |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause |
| golang.org/x/text | v0.44.0 | BSD-3-Clause |
| gopkg.in/ini.v1 | v1.67.3 | Apache-2.0 |

Single sign-on added no module: the OIDC client (discovery, PKCE, the code exchange and RS256 ID token verification) uses only the Go standard library,
and the SSO screens use no new npm package.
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

### npm packages of the CLI (not shipped)

The CLI has no runtime dependencies: `cli/package.json` lists none, and the tarball the server hands out holds only its `package.json`
and the compiled `dist/*.js`. `cli/package-lock.json` has 3 packages, all dev-only, used to type-check, test and compile it:
typescript 6.0.3 (Apache-2.0), @types/node 22.20.7 (MIT) and undici-types 6.21.0 (MIT, a dependency of @types/node).

### npm packages of the end-to-end tests

`test/e2e` is a private package for the end-to-end tests (`make e2e`) and the test tools (`tools/slowest-tests.ts`, which make test-timed runs, `tools/env-table.ts`, which checks the [configuration](../README.md#configuration) table, `tools/readme-check.ts`, which checks the documents' images and links, `tools/smoke.ts`, which `make smoke` runs, `tools/release-image-check.sh`, which `make image-check` runs, and `tools/readme-assets/`, which `make readme-assets` runs).
None of it is shipped: nothing in it is in the binary, the image or the CLI. `test/e2e/package-lock.json` has 4 packages, all dev-only:

| Package | Version | License | Used for |
|---|---|---|---|
| playwright-core | 1.65.1 | Apache-2.0 | Driving Chrome in `make e2e` and `make readme-assets`. It never downloads a browser by itself. |
| typescript | 6.0.3 | Apache-2.0 | The type check. |
| @types/node | 24.19.4 | MIT | The type check. |
| undici-types | 7.24.6 | MIT | A dependency of @types/node. |

The test IdP (`test/e2e/harness/idp.ts`) and the rest of the harness use only Node.js's own modules; Node.js runs the TypeScript directly.
