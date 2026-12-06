import { kpiEntries, kpiKinds, type Group, type KpiKind, type KpiWeek, type User } from '../api/client'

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

// Twelve weeks of usage as GET /api/admin/kpis answers it, oldest first and
// the current week last. AI takes over the publishing as the weeks go by;
// one week in the middle had nothing at all, so its share is null.
const kpiStarts = [
  '2026-09-07', '2026-09-14', '2026-09-21', '2026-09-28', '2026-10-05', '2026-10-12',
  '2026-10-19', '2026-10-26', '2026-11-02', '2026-11-09', '2026-11-16', '2026-11-23',
]

// counts per kind are [screen, cli, mcp].
function kpiWeek(i: number, newDecks: number, counts: Record<KpiKind, [number, number, number]>): KpiWeek {
  const c = Object.fromEntries(
    kpiKinds.map((k) => [k, Object.fromEntries(kpiEntries.map((e, j) => [e, counts[k][j]!]))]),
  ) as KpiWeek['counts']
  const operations = kpiKinds.reduce((n, k) => n + counts[k][0] + counts[k][1] + counts[k][2], 0)
  const ai = kpiKinds.reduce((n, k) => n + counts[k][1] + counts[k][2], 0)
  return {
    week: `2026-W${String(37 + i).padStart(2, '0')}`,
    start: kpiStarts[i]!,
    decks_published: newDecks,
    decks_opened: counts.open[0] + counts.open[1] + counts.open[2],
    operations,
    ai_client_operation_share: operations === 0 ? null : ai / operations,
    counts: c,
  }
}

const nothing: Record<KpiKind, [number, number, number]> = {
  publish: [0, 0, 0],
  open: [0, 0, 0],
  search: [0, 0, 0],
  visibility: [0, 0, 0],
  restore: [0, 0, 0],
  delete: [0, 0, 0],
}

export const kpiWeeks: KpiWeek[] = Array.from({ length: 12 }, (_, i) =>
  i === 5
    ? kpiWeek(i, 0, nothing)
    : kpiWeek(i, 1 + (i % 4), {
        publish: [Math.max(0, 4 - i), 1 + i, Math.floor(i / 2)],
        open: [40 + 3 * i, i, 2 * i],
        search: [12 + i, 0, 3 * i],
        visibility: [2, i % 3, i % 2],
        restore: [i % 2, 0, i === 11 ? 1 : 0],
        delete: [i % 3 === 0 ? 1 : 0, 0, 0],
      }),
)

// A new instance: twelve weeks with nothing counted.
export const emptyKpiWeeks: KpiWeek[] = kpiStarts.map((_, i) => kpiWeek(i, 0, nothing))

// The last week of a big instance, numbers in the thousands.
export const busyKpiWeeks: KpiWeek[] = [
  kpiWeek(11, 128, {
    publish: [212, 1840, 935],
    open: [10422, 1204, 3310],
    search: [2310, 15, 4410],
    visibility: [148, 220, 97],
    restore: [12, 30, 8],
    delete: [41, 6, 2],
  }),
]
