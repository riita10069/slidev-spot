import type { Group, User } from '../api/client'

// Users and groups for the admin screen's stories and tests. One name is
// long, to see that rows wrap instead of overflowing.
export const root: User = { id: 1, username: 'root', role: 'admin', source: 'local' }
export const aiko: User = { id: 2, username: 'aiko', role: 'user', source: 'local' }
export const kenji: User = { id: 3, username: 'kenji', role: 'admin', source: 'local' }
export const longName: User = {
  id: 4,
  username: 'a-very-long-username-for-the-design-team',
  role: 'user',
  source: 'local',
}

export const users: User[] = [aiko, kenji, longName, root]

export const groups: Group[] = [
  { id: 10, name: 'Design', source: 'local', members: [aiko, longName] },
  { id: 11, name: 'Platform engineering and site reliability', source: 'local', members: [kenji] },
  { id: 12, name: 'New hires', source: 'local', members: [] },
]

// With SSO: aiko also signs in through the identity provider, as a separate
// account with the same username, and the IdP's groups arrive read-only.
// One IdP group has the name of a local one.
export const aikoSSO: User = { id: 5, username: 'aiko', role: 'user', source: 'sso' }
export const ben: User = { id: 6, username: 'ben@example.com', role: 'user', source: 'sso' }

export const ssoUsers: User[] = [aiko, aikoSSO, ben, kenji, root]

export const idpGroup: Group = { id: 20, name: 'engineering', source: 'idp', members: [aikoSSO, ben] }

export const mixedGroups: Group[] = [
  { id: 10, name: 'Design', source: 'local', members: [aiko, aikoSSO] },
  idpGroup,
  { id: 21, name: 'Design', source: 'idp', members: [ben] },
  { id: 12, name: 'New hires', source: 'local', members: [] },
]
