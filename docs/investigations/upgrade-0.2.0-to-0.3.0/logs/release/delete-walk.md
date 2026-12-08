# The delete charter walk, 2026-12-08 03:24–03:31 UTC (as the walker reported it)

`manual/delete.md`, walked by a helper agent in the sandbox browser and with the API, MCP and the served CLI, against the rig's product
at `bb3fd73`. The helper recorded the charter as **passed**. This is its report, lightly shortened; it kept no command logs, so the
screenshots in [`screens/`](screens) (taken by the helper, lossless WebP of the browser's PNGs) are the only artifacts.

1. Setup, as u-aiko: deck 1 `dba647661adb1803` (`del-walk-one`) published twice (version 1 "Cache invalidation design review", version 2
   "Lumen Analytics — 導入のご提案"), deck 2 `170b8551535c9bf3` (`del-walk-two`, 「四半期の振り返り」), both `signed_in`. Two share links on
   deck 1 (latest, and version 1). Ben opened both links and saw the deck (`ben-share-latest-before`).
2. Nobody else can delete: Ben's deck page shows only Full screen, no Share and no Delete deck (`ben-deck-page-no-delete`).
   `DELETE /api/decks/<id>` as u-ben 404, as u-chika 404, random id 404. Ben's `ssp_` token with `delete <id> --yes`: exit 1, "has no
   deck … of yours" (`--json`: `not_found`). Aiko's list still held both decks.
3. Deleting from the deck page (`aiko-delete-dialog`, `aiko-after-delete`): the dialog names the deck and says every version, share link
   and view count goes with it and it cannot be undone; only Delete for good is red. Enter (focus on Cancel), Esc and Cancel closed it,
   and the product log shows no DELETE for them. Delete for good sent DELETE → 204 and landed on the deck list without the deck.
   Operations: 2 (Delete deck, Delete for good).
4. Deck 1 and the random id `dba647661adb1804` answered the same: API (Aiko and Ben) 404 `not_found` for the deck, `/versions`,
   `/versions/1`, `/versions/2`, `/stats`, `/links`, `/visibility`; the deck URL and the version 1 URL show "Deck not found"
   (`deleted-version-url`); lists and searches empty for both users for title words, body words, tags, id and name, while 振り返り still
   found deck 2 (`aiko-search-title-word` is the title word "Lumen", "No decks found"; body-word search was checked through the API);
   `/api/shared/<token>` signed out 404 for both links, same as a tampered token; decks origin 404 for the old grant URL, the old cookie on
   `/`, a JS asset and `slides.md`, same as a bogus grant; MCP `search_decks` nothing, `read_deck` "No deck with this deck_id was found",
   same as for the random id.
5. Deck 2 with the CLI: no terminal and no `--yes` → exit 2, asks for `--yes` (also with `y` piped in). On a terminal: `delete
   "四半期の振り返り" (170b8551535c9bf3) with all its versions, share links and views? This cannot be undone. [y/N]`; `n`, empty and `nope`
   → "nothing was deleted", exit 1, no DELETE sent; `y` → 204, exit 0, then gone from lists, search, API and MCP. An OAuth `ssa_` access
   token got 403 `forbidden` from the CLI and the API, for the real id and a random one.
6. Japanese screen (`ja-delete-dialog`, `ja-after-delete`): 資料を削除 opens 「四半期の振り返り」を削除しますか？ with やめる and a red 完全に削除する.
   To see the delete work in Japanese, one more deck, `e1e4a03121f8dd3f`, was deleted there; it landed on the empty list.
7. Admin Usage, Delete (`usage-before`, `usage-after`): 0 before; 2 after steps 3 and 5 (screen 1, CLI 1); 3 after the extra Japanese
   delete (screen 2, CLI 1). The refused 403/404 attempts were not counted; no titles or owner names shown.

Noted, not failures: no message confirms the delete after it (the deck is just gone from the list); npx's spinner leaves `\|` before the
CLI's `[y/N]` question; the browser tool sometimes reported the previous page's state.

`home` is the rig's home-loads screenshot from `verify` at 03:50 UTC (the sign-in page).
