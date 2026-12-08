# End-to-end test decks

Small handmade decks for `test/e2e/suite/*.test.ts`: a `slides.md` with known English and Japanese words and tags, and a
`dist/index.html` standing in for a Slidev build. The tests also use the real Slidev build of the sales-pitch deck that is
committed under `.formica` (found with `git ls-files`, decoded into a temporary directory, never written to).

| Deck | Title | Tags | Words the tests search for |
|---|---|---|---|
| `onboarding` | Onboarding Handbook — 新人研修の手引き | `onboarding`, `研修` | `handbo` (part of Handbook), `研修` |
| `roadmap` | Product Roadmap — 製品ロードマップ | `roadmap`, `planning` | `milest` (part of milestones), `導入` |
| `probe` | Isolation Probe — 分離の確認 | `probe` | none: its script fetches the framing app's `/api/me` and `/api/decks` with `credentials: 'include'`, reads `document.cookie` and writes the outcomes into its page (`isolation.test.ts`) |

`permissions.test.ts` writes its hidden deck, with new unique words, into a temporary directory instead.

`test/e2e/tools/smoke.ts` (`make smoke`) publishes `onboarding` to a running product and checks that its decks origin serves
`Welcome aboard`.
