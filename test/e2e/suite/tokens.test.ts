// Personal API tokens, made the three ways there are: on /settings in the
// browser (shown once, then works as Bearer), through the API (and revoked:
// then 401 invalid_token), and with the binary's `token create`.
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { browserTest } from '../harness/browser.ts'
import { api, newUser, p, signIn, signInWithForm, unique, type User } from '../harness/product.ts'

type ApiError = { error: { code: string } }

browserTest('a token made on /settings is shown once and works as Bearer on /api/me', async (page) => {
  const user = await newUser('settings')
  await signInWithForm(page, user.username, user.password)
  await page.waitForURL((url) => url.pathname === '/')
  await page.goto(`${p.appUrl}/settings`)
  const name = unique('laptop')
  await page.getByLabel('Token name').fill(name)
  await page.getByRole('button', { name: 'Create token' }).click()
  const shown = page.locator('section.callout .code .text')
  await shown.waitFor()
  const token = (await shown.textContent())?.trim() ?? ''
  assert.notEqual(token, '')
  await page.locator('li.row .name').getByText(name, { exact: true }).waitFor()

  const me = await api<User>('/api/me', { token })
  assert.equal(me.status, 200)
  assert.equal(me.body.username, user.username)

  // Once: after a reload the list still names it, the token is nowhere.
  await page.reload()
  await page.locator('li.row .name').getByText(name, { exact: true }).waitFor()
  assert.equal(await page.locator('section.callout').count(), 0)
  assert.ok(!(await page.content()).includes(token), 'the page no longer holds the token')
})

test('POST /api/tokens makes a token that works until it is revoked, then 401 invalid_token', async () => {
  const user = await newUser('api-token')
  const cookie = await signIn(user.username, user.password)
  const name = unique('ci')
  const made = await api<{ id: number; name: string; token: string }>('/api/tokens', { cookie }, { method: 'POST', json: { name } })
  assert.equal(made.status, 201)
  assert.equal(made.body.name, name)
  const { id, token } = made.body

  const me = await api<User>('/api/me', { token })
  assert.equal(me.status, 200)
  assert.deepEqual([me.body.username, me.body.source], [user.username, 'local'])

  const list = await api<{ tokens: Record<string, unknown>[] }>('/api/tokens', { token })
  assert.deepEqual(list.body.tokens.map((t) => [t.id, t.name, 'token' in t]), [[id, name, false]])

  assert.equal((await api(`/api/tokens/${id}`, { cookie }, { method: 'DELETE' })).status, 204)
  const after = await api<ApiError>('/api/me', { token })
  assert.equal(after.status, 401)
  assert.equal(after.body.error.code, 'invalid_token')
  assert.match(after.headers.get('www-authenticate') ?? '', /invalid_token/)
})

test("the binary's token create makes a token of that user", async () => {
  const user = await newUser('cli-token')
  const token = p.createToken({ user: user.username, name: unique('agent') })
  assert.match(token, /^\S+$/)
  const me = await api<User>('/api/me', { token })
  assert.equal(me.status, 200)
  assert.deepEqual([me.body.username, me.body.role, me.body.source], [user.username, 'user', 'local'])
})
