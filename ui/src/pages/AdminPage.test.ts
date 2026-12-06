import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { aiko, aikoSSO, emptyKpiWeeks, kenji, kpiWeeks, root } from '../test/admin-fixtures'
import { apiError, json, mockFetch } from '../test/fetch'

const noContent = () => new Response(null, { status: 204 })

async function admin(routes: Parameters<typeof mockFetch>[0], me = root) {
  const calls = mockFetch({ 'GET /api/me': () => json(200, me), ...routes })
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] }, attachTo: document.body })
  await router.push('/admin')
  await flushPromises()
  return { calls, router, app }
}

function row(app: VueWrapper, username: string) {
  const r = app.findAll('li.row').find((li) => li.get('.username').text() === username)
  if (!r) throw new Error(`no row for ${username}`)
  return r
}

async function confirmRemove(scope: { get: VueWrapper['get'] }) {
  await scope.get('button.ask').trigger('click')
  await scope.get('button.confirm').trigger('click')
  await flushPromises()
}

describe('AdminPage', () => {
  let app: VueWrapper | undefined
  beforeEach(() => {
    document.documentElement.lang = 'en'
    currentUser.value = null
  })
  afterEach(() => {
    app?.unmount()
    app = undefined
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
  })

  it('lists the users with their roles', async () => {
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    }))
    expect(app.find('h1').text()).toBe('Admin')
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['aiko', 'root'])
    expect(row(app, 'root').text()).toContain('Admin')
    expect(row(app, 'root').text()).toContain('You')
    expect(row(app, 'aiko').text()).toContain('User')
  })

  it('creates a user, as a user unless admin is checked', async () => {
    const created = { id: 5, username: 'mika', role: 'user' }
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'POST /api/admin/users': () => json(201, created),
    })
    app = a
    await app.get('#new-user-username').setValue('Mika')
    await app.get('#new-user-password').setValue('mika-password')
    await app.get('form.user-create-form').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST')!
    expect(JSON.parse(post.init.body as string)).toEqual({
      username: 'Mika',
      password: 'mika-password',
      role: 'user',
    })
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['root', 'mika'])
    expect(app.get('[role="status"]').text()).toBe('Added mika.')
    expect((app.get('#new-user-username').element as HTMLInputElement).value).toBe('')
    expect((app.get('#new-user-password').element as HTMLInputElement).value).toBe('')
  })

  it('creates an admin when the box is checked', async () => {
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'POST /api/admin/users': () => json(201, { id: 6, username: 'nao', role: 'admin' }),
    })
    app = a
    await app.get('#new-user-username').setValue('nao')
    await app.get('#new-user-password').setValue('nao-password')
    await app.get('#new-user-admin').setValue(true)
    await app.get('form.user-create-form').trigger('submit')
    await flushPromises()
    expect(JSON.parse(calls.find((c) => c.method === 'POST')!.init.body as string).role).toBe('admin')
    expect(row(app, 'nao').text()).toContain('Admin')
  })

  it.each([
    ['username_taken', 409, 'That username is already taken.'],
    ['invalid_password', 400, 'The password must be 8 to 72 characters.'],
    ['internal', 500, 'Something went wrong. Try again.'],
  ])('shows %s in the form and keeps what was typed', async (code, status, message) => {
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'POST /api/admin/users': () => apiError(status, code),
    }))
    await app.get('#new-user-username').setValue('root')
    await app.get('#new-user-password').setValue('short')
    await app.get('form.user-create-form').trigger('submit')
    await flushPromises()
    expect(app.get('form.user-create-form [role="alert"]').text()).toBe(message)
    expect((app.get('#new-user-username').element as HTMLInputElement).value).toBe('root')
  })

  it('removes a user only after the confirm step', async () => {
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [{ id: 10, name: 'Design', members: [aiko] }] }),
      'DELETE /api/admin/users/2': noContent,
    })
    app = a
    const r = row(app, 'aiko')
    expect(r.get('button.ask').attributes('aria-label')).toBe('Remove aiko')
    await r.get('button.ask').trigger('click')
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    // Cancel goes back without removing.
    await r.get('button.cancel').trigger('click')
    expect(r.find('button.confirm').exists()).toBe(false)
    await confirmRemove(r)
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual(['/api/admin/users/2'])
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['root'])
    expect(app.get('[role="status"]').text()).toBe('Removed aiko.')
  })

  it('disables removing the only admin and says why', async () => {
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    }))
    const ask = row(app, 'root').get('button.ask')
    expect(ask.attributes('disabled')).toBeDefined()
    expect(app.get(`#${ask.attributes('aria-describedby')}`).text()).toBe(
      'The only admin cannot be removed. Make another admin first.',
    )
    expect(row(app, 'aiko').get('button.ask').attributes('disabled')).toBeUndefined()
  })

  it('shows the last_admin message when the server refuses, and reloads', async () => {
    // The list shows two admins, but kenji has gone meanwhile.
    let listed = [kenji, root]
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: listed }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'DELETE /api/admin/users/1': () => apiError(409, 'last_admin'),
    })
    app = a
    listed = [root]
    await confirmRemove(row(app, 'root'))
    expect(app.get('.notice [role="alert"]').text()).toBe(
      'The last admin cannot be removed. Make another admin first.',
    )
    expect(calls.filter((c) => c.path === '/api/admin/users' && c.method === 'GET')).toHaveLength(2)
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['root'])
    expect(row(app, 'root').get('button.ask').attributes('disabled')).toBeDefined()
    // The pressed button is disabled now, so focus is on the list heading.
    expect(document.activeElement?.id).toBe('admin-users-title')
  })

  it('shows the last_admin message in Japanese', async () => {
    document.documentElement.lang = 'ja'
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [kenji, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'DELETE /api/admin/users/1': () => apiError(409, 'last_admin'),
    }))
    await confirmRemove(row(app, 'root'))
    expect(app.get('.notice [role="alert"]').text()).toBe(
      '最後の管理者は削除できません。先に別の管理者を作ってください。',
    )
  })

  it('adds a member picked from the users who are not in the group', async () => {
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, kenji, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [{ id: 10, name: 'Design', members: [aiko] }] }),
      'PUT /api/admin/groups/10/members/3': noContent,
    })
    app = a
    await app.get('#admin-tab-groups').trigger('click')
    const card = app.get('article.group-card')
    const select = card.get('select')
    expect(select.findAll('option:not([disabled])').map((o) => o.text())).toEqual(['kenji', 'root'])
    expect(card.get('form.add button').attributes('disabled')).toBeDefined()
    await select.setValue('3')
    await card.get('form.add').trigger('submit')
    await flushPromises()
    expect(calls.filter((c) => c.method === 'PUT').map((c) => c.path)).toEqual([
      '/api/admin/groups/10/members/3',
    ])
    expect(card.findAll('.member-name').map((m) => m.text())).toEqual(['aiko', 'kenji'])
    expect(app.get('[role="status"]').text()).toBe('Added kenji to Design.')
  })

  it('removes a member and a group', async () => {
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [{ id: 10, name: 'Design', members: [aiko] }] }),
      'DELETE /api/admin/groups/10/members/2': noContent,
      'DELETE /api/admin/groups/10': noContent,
    })
    app = a
    await app.get('#admin-tab-groups').trigger('click')
    const card = app.get('article.group-card')
    expect(card.get('.member-remove').attributes('aria-label')).toBe('Remove aiko from Design')
    await card.get('.member-remove').trigger('click')
    await flushPromises()
    expect(card.find('.member').exists()).toBe(false)
    expect(app.get('[role="status"]').text()).toBe('Removed aiko from Design.')
    await confirmRemove(card)
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual([
      '/api/admin/groups/10/members/2',
      '/api/admin/groups/10',
    ])
    expect(app.find('article.group-card').exists()).toBe(false)
    expect(app.text()).toContain('No groups yet.')
  })

  it('creates a group, and shows group_name_taken', async () => {
    let taken = false
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'POST /api/admin/groups': () =>
        taken ? apiError(409, 'group_name_taken') : json(201, { id: 20, name: 'Design', members: [] }),
    }))
    await app.get('#admin-tab-groups').trigger('click')
    await app.get('#new-group-name').setValue('Design')
    await app.get('form.group-create-form').trigger('submit')
    await flushPromises()
    expect(app.get('article.group-card h3').text()).toBe('Design')
    expect(app.get('[role="status"]').text()).toBe('Added the group Design.')
    taken = true
    await app.get('#new-group-name').setValue('Design')
    await app.get('form.group-create-form').trigger('submit')
    await flushPromises()
    expect(app.get('form.group-create-form [role="alert"]').text()).toBe(
      'A group with that name already exists.',
    )
  })

  it('reloads when something is already gone', async () => {
    let listed = [aiko, root]
    const { calls, app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: listed }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'DELETE /api/admin/users/2': () => apiError(404, 'not_found'),
    })
    app = a
    listed = [root]
    await confirmRemove(row(app, 'aiko'))
    expect(app.get('.notice [role="alert"]').text()).toBe('It is already gone. The list has been refreshed.')
    expect(calls.filter((c) => c.path === '/api/admin/users' && c.method === 'GET')).toHaveLength(2)
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['root'])
  })

  it('moves focus to the list heading after a removal', async () => {
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'DELETE /api/admin/users/2': noContent,
    }))
    await confirmRemove(row(app, 'aiko'))
    expect(document.activeElement?.id).toBe('admin-users-title')
  })

  it('keeps each row busy until its own request ends', async () => {
    let finishAiko: (r: Response) => void = () => {}
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, kenji, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
      'DELETE /api/admin/users/2': () => new Promise<Response>((r) => (finishAiko = r)),
      'DELETE /api/admin/users/3': noContent,
    }))
    await confirmRemove(row(app, 'aiko'))
    await confirmRemove(row(app, 'kenji'))
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['aiko', 'root'])
    expect(row(app, 'aiko').get('button.ask').attributes('disabled')).toBeDefined()
    finishAiko(noContent())
    await flushPromises()
    expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['root'])
  })

  it('keeps the picked user when adding fails', async () => {
    ;({ app } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      'GET /api/admin/groups': () => json(200, { groups: [{ id: 10, name: 'Design', members: [] }] }),
      'PUT /api/admin/groups/10/members/2': () => apiError(500, 'internal'),
    }))
    await app.get('#admin-tab-groups').trigger('click')
    await app.get('article.group-card select').setValue('2')
    await app.get('article.group-card form.add').trigger('submit')
    await flushPromises()
    expect(app.get('.notice [role="alert"]').text()).toBe('Something went wrong. Try again.')
    expect((app.get('article.group-card select').element as HTMLSelectElement).value).toBe('2')
  })

  it('shows IdP groups read-only next to local ones', async () => {
    const { app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, aikoSSO, root] }),
      'GET /api/admin/groups': () =>
        json(200, {
          groups: [
            { id: 10, name: 'Design', source: 'local', members: [aiko] },
            { id: 20, name: 'Design', source: 'idp', members: [aikoSSO] },
          ],
        }),
    })
    app = a
    await app.get('#admin-tab-groups').trigger('click')
    const [local, idp] = app.findAll('article.group-card')
    expect(local!.find('.idp').exists()).toBe(false)
    expect(local!.find('button.ask').exists()).toBe(true)
    expect(local!.findAll('option:not([disabled])').map((o) => o.text())).toEqual(['aiko (SSO)', 'root'])
    expect(idp!.get('.idp').text()).toBe('From IdP')
    expect(idp!.findAll('button')).toHaveLength(0)
    expect(idp!.find('form').exists()).toBe(false)
    await app.get('#admin-tab-users').trigger('click')
    expect(app.findAll('li.row .sso')).toHaveLength(1)
  })

  it('shows the idp_group message when the server refuses an edit', async () => {
    const { app: a } = await admin({
      'GET /api/admin/users': () => json(200, { users: [aiko, root] }),
      // The list still says local: the group became the IdP's since.
      'GET /api/admin/groups': () => json(200, { groups: [{ id: 10, name: 'Design', source: 'local', members: [aiko] }] }),
      'DELETE /api/admin/groups/10/members/2': () => apiError(409, 'idp_group'),
    })
    app = a
    await app.get('#admin-tab-groups').trigger('click')
    await app.get('.member-remove').trigger('click')
    await flushPromises()
    expect(app.get('.notice [role="alert"]').text()).toBe(
      'This group comes from the identity provider and cannot be changed here.',
    )
  })

  describe('usage tab', () => {
    const lists = {
      'GET /api/admin/users': () => json(200, { users: [root] }),
      'GET /api/admin/groups': () => json(200, { groups: [] }),
    }

    it('asks for the usage only when its tab is first opened', async () => {
      const { calls, app: a } = await admin({ ...lists, 'GET /api/admin/kpis': () => json(200, { weeks: kpiWeeks }) })
      app = a
      expect(app.findAll('[role="tab"]').map((t) => t.text())).toEqual(['Users', 'Groups', 'Usage'])
      expect(calls.some((c) => c.path.startsWith('/api/admin/kpis'))).toBe(false)
      await app.get('#admin-tab-kpis').trigger('click')
      expect(app.get('#admin-panel-kpis .loading').text()).toBe('Loading…')
      await flushPromises()
      const panel = app.get('#admin-panel-kpis')
      expect(panel.attributes('aria-labelledby')).toBe('admin-tab-kpis')
      expect(app.get('#admin-tab-kpis').attributes('aria-selected')).toBe('true')
      expect(panel.get('h2').text()).toBe('Usage by week')
      expect(panel.findAll('tbody tr.week-row')).toHaveLength(12)
      expect(panel.get('tbody tr.week-row .key').text()).toContain(kpiWeeks[11]!.week)
      // Going back and forth does not ask again.
      await app.get('#admin-tab-users').trigger('click')
      expect(app.find('#admin-panel-kpis').exists()).toBe(false)
      expect(app.findAll('li.row .username').map((u) => u.text())).toEqual(['root'])
      await app.get('#admin-tab-kpis').trigger('click')
      await flushPromises()
      expect(app.findAll('#admin-panel-kpis tbody tr.week-row')).toHaveLength(12)
      expect(calls.filter((c) => c.path.startsWith('/api/admin/kpis')).map((c) => `${c.method} ${c.path}`)).toEqual([
        'GET /api/admin/kpis',
      ])
    })

    it('says nothing was counted on a new instance', async () => {
      ;({ app } = await admin({ ...lists, 'GET /api/admin/kpis': () => json(200, { weeks: emptyKpiWeeks }) }))
      await app.get('#admin-tab-kpis').trigger('click')
      await flushPromises()
      expect(app.find('#admin-panel-kpis table').exists()).toBe(false)
      expect(app.get('#admin-panel-kpis .empty-title').text()).toBe('Nothing counted yet.')
    })

    it('offers a retry when the usage does not load', async () => {
      let fail = true
      const { calls, app: a } = await admin({
        ...lists,
        'GET /api/admin/kpis': () => (fail ? apiError(500, 'internal') : json(200, { weeks: kpiWeeks })),
      })
      app = a
      await app.get('#admin-tab-kpis').trigger('click')
      await flushPromises()
      expect(app.get('#admin-panel-kpis [role="alert"]').text()).toBe('Could not load the usage.')
      expect(app.find('#admin-panel-kpis table').exists()).toBe(false)
      fail = false
      await app.get('button.retry-kpis').trigger('click')
      await flushPromises()
      expect(app.find('#admin-panel-kpis [role="alert"]').exists()).toBe(false)
      expect(app.findAll('#admin-panel-kpis tbody tr.week-row')).toHaveLength(12)
      expect(calls.filter((c) => c.path === '/api/admin/kpis')).toHaveLength(2)
    })

    it('shows the usage even when the user list failed to load', async () => {
      ;({ app } = await admin({
        'GET /api/admin/users': () => apiError(500, 'internal'),
        'GET /api/admin/groups': () => json(200, { groups: [] }),
        'GET /api/admin/kpis': () => json(200, { weeks: kpiWeeks }),
      }))
      expect(app.text()).toContain('Something went wrong. Try again.')
      await app.get('#admin-tab-kpis').trigger('click')
      await flushPromises()
      expect(app.findAll('#admin-panel-kpis tbody tr.week-row')).toHaveLength(12)
    })

    it('speaks Japanese', async () => {
      document.documentElement.lang = 'ja'
      ;({ app } = await admin({ ...lists, 'GET /api/admin/kpis': () => json(200, { weeks: kpiWeeks }) }))
      expect(app.get('#admin-tab-kpis').text()).toBe('利用状況')
      await app.get('#admin-tab-kpis').trigger('click')
      await flushPromises()
      expect(app.get('#admin-panel-kpis h2').text()).toBe('週ごとの利用状況')
      expect(app.get('#admin-panel-kpis thead th.kpi').text()).toBe('置かれた資料')
    })
  })
})
