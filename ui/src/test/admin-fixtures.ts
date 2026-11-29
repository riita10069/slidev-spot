import type { Group, User } from '../api/client'

// Users and groups for the admin screen's stories and tests. One name is
// long, to see that rows wrap instead of overflowing.
export const root: User = { id: 1, username: 'root', role: 'admin' }
export const aiko: User = { id: 2, username: 'aiko', role: 'user' }
export const kenji: User = { id: 3, username: 'kenji', role: 'admin' }
export const longName: User = { id: 4, username: 'a-very-long-username-for-the-design-team', role: 'user' }

export const users: User[] = [aiko, kenji, longName, root]

export const groups: Group[] = [
  { id: 10, name: 'Design', members: [aiko, longName] },
  { id: 11, name: 'Platform engineering and site reliability', members: [kenji] },
  { id: 12, name: 'New hires', members: [] },
]
