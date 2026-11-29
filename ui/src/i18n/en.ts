// English is the source of truth: every key lives here first, and ja.ts must
// have exactly the same keys.
export const en = {
  'home.title': 'Decks',
  'home.empty.title': 'No decks yet',
  'home.empty.description':
    'Publish a Slidev deck from your terminal and it shows up here, ready to share.',
  'code.copy': 'Copy',
  'code.copied': 'Copied',
  'signin.title': 'Sign in',
  'signin.lead': "Sign in to open your team's decks.",
  'signin.username': 'Username',
  'signin.password': 'Password',
  'signin.submit': 'Sign in',
  'signin.submitting': 'Signing in…',
  'signin.error.failed': 'The username or password is incorrect.',
  'signin.error.throttled': 'Too many attempts. Try again later.',
  'session.admin': 'Admin',
  'session.signOut': 'Sign out',
  'session.signOutFailed': 'Could not sign out. Try again.',
  'error.generic': 'Something went wrong. Try again.',
}

export type Messages = typeof en
export type MessageKey = keyof Messages
