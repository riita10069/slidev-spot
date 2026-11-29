// English is the source of truth: every key lives here first, and ja.ts must
// have exactly the same keys.
export const en = {
  'home.title': 'Decks',
  'home.empty.title': 'No decks yet',
  'home.empty.description':
    'Publish a Slidev deck from your terminal and it shows up here, ready to share.',
  'code.copy': 'Copy',
  'code.copied': 'Copied',
}

export type Messages = typeof en
export type MessageKey = keyof Messages
