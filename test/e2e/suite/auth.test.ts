// Signing in and out: sign-out ends the session (not just the cookie), a
// signed-out page goes to /signin?next= and back after signing in, and SSO
// against the test IdP signs in through the browser, with the IdP's groups
// showing for the admin.
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { browserTest } from '../harness/browser.ts'
import { admin, api, eventually, newUser, p, signIn, signInWithForm, type User } from '../harness/product.ts'

browserTest('signing out on the home page ends the session', async (page) => {
  const user = await newUser('signout')
  await signInWithForm(page, user.username, user.password)
  await page.waitForURL((url) => url.pathname === '/')
  await page.locator('.user-menu .username').getByText(user.username, { exact: true }).waitFor()
  const cookie = (await page.context().cookies(p.appUrl)).find((c) => c.name === 'slidev_spot_session')
  assert.ok(cookie, 'signing in set the session cookie')

  await page.getByRole('button', { name: 'Sign out' }).click()
  await page.waitForURL((url) => url.pathname === '/signin')
  assert.equal((await page.request.get(`${p.appUrl}/api/me`)).status(), 401)
  // The session itself is gone, not only the browser's cookie.
  const reused = await api('/api/me', { cookie: `${cookie.name}=${cookie.value}` })
  assert.equal(reused.status, 401)
})

test('DELETE /api/session ends the session of its cookie', async () => {
  const user = await newUser('signout-api')
  const cookie = await signIn(user.username, user.password)
  assert.equal((await api<User>('/api/me', { cookie })).body.username, user.username)
  assert.equal((await api('/api/session', { cookie }, { method: 'DELETE' })).status, 204)
  assert.equal((await api('/api/me', { cookie })).status, 401)
})

browserTest('a signed-out page goes to /signin?next= and back there after signing in', async (page) => {
  const user = await newUser('next')
  await page.goto(`${p.appUrl}/settings`)
  await page.waitForURL((url) => url.pathname === '/signin')
  assert.equal(new URL(page.url()).searchParams.get('next'), '/settings')
  await signInWithForm(page, user.username, user.password)
  await page.waitForURL((url) => url.pathname === '/settings')
  await page.getByRole('heading', { level: 1, name: 'Settings' }).waitFor()
})

browserTest('SSO signs in through the test IdP and its groups show for the admin', async (page) => {
  await page.goto(`${p.appUrl}/signin`)
  await page.getByRole('link', { name: 'Sign in with SSO' }).click()
  await page.waitForURL((url) => url.href.startsWith(p.idp.issuer))
  await page.getByRole('button', { name: 'Sign in as Chika' }).click()
  await page.waitForURL((url) => url.origin === new URL(p.appUrl).origin && url.pathname === '/')
  await page.locator('.user-menu .username').getByText('chika', { exact: true }).waitFor()

  const me = await page.request.get(`${p.appUrl}/api/me`)
  assert.equal(me.status(), 200)
  const body = (await me.json()) as User
  assert.deepEqual([body.username, body.role, body.source], ['chika', 'user', 'sso'])

  type Group = { name: string; source: string; members: { username: string }[] }
  const groups = await eventually('the IdP groups', async () => {
    const res = await api<{ groups: Group[] }>('/api/admin/groups', admin())
    assert.equal(res.status, 200)
    const idp = res.body.groups.filter((g) => g.source === 'idp' && g.members.some((m) => m.username === 'chika'))
    return idp.length === 2 ? idp : undefined
  })
  assert.deepEqual(groups.map((g) => g.name).sort(), ['engineering', 'sales'])
})
