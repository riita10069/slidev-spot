# End-to-end test decks

Small handmade decks for `test/e2e/suite/*.test.ts`: a `slides.md` with known English and Japanese words and tags, and a
`dist/index.html` standing in for a Slidev build. The tests also use the real Slidev build of the sales-pitch deck that is
committed under `.formica` (found with `git ls-files`, decoded into a temporary directory, never written to).

| Deck | Title | Tags | Words the tests search for |
|---|---|---|---|
| `onboarding` | Onboarding Handbook — 新人研修の手引き | `onboarding`, `研修` | `handbo` (part of Handbook), `研修` |
| `roadmap` | Product Roadmap — 製品ロードマップ | `roadmap`, `planning` | `milest` (part of milestones), `導入` |
