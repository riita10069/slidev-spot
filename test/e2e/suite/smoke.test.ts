// Smoke tests: the product is up and the local admin can sign in, through the
// sign-in screen and through the API, and a wrong password is refused.
import assert from 'node:assert/strict'
import { test } from 'node:test'

import { browserTest } from '../harness/browser.ts'
import { product } from '../harness/context.ts'

const p = product()

test('healthz answers 200 ok', async () => {
  const res = await fetch(`${p.appUrl}/healthz`)
  assert.equal(res.status, 200)
  assert.equal((await res.text()).trim(), 'ok')
})

browserTest('the admin signs in on the sign-in screen and home shows them', async (page) => {
  await page.goto(p.appUrl)
  await page.waitForURL(/\/signin/)
  await page.getByLabel('Username').fill(p.admin.username)
  await page.getByLabel('Password').fill(p.admin.password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.waitForURL((url) => url.pathname === '/')
  await page.locator('.user-menu .username').getByText(p.admin.username, { exact: true }).waitFor()
  await page.getByRole('button', { name: 'Sign out' }).waitFor()
})

test('the admin signs in with POST /api/session', async () => {
  const res = await fetch(`${p.appUrl}/api/session`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ username: p.admin.username, password: p.admin.password }),
  })
  assert.equal(res.status, 204)
  const cookie = res.headers.getSetCookie().find((c) => c.startsWith('slidev_spot_session='))
  assert.ok(cookie, 'the response sets the session cookie')
  assert.match(cookie, /HttpOnly/i)

  const me = await fetch(`${p.appUrl}/api/me`, { headers: { cookie: cookie.split(';')[0] ?? '' } })
  assert.equal(me.status, 200)
  const body = (await me.json()) as { username: string; role: string; source: string }
  assert.deepEqual([body.username, body.role, body.source], [p.admin.username, 'admin', 'local'])
})

browserTest('a wrong password shows an error and stays on the sign-in screen', async (page) => {
  await page.goto(`${p.appUrl}/signin`)
  await page.getByLabel('Username').fill(p.admin.username)
  await page.getByLabel('Password').fill(`${p.admin.password}-wrong`)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.getByRole('alert').getByText('The username or password is incorrect.').waitFor()
  assert.equal(new URL(page.url()).pathname, '/signin')
  const me = await page.request.get(`${p.appUrl}/api/me`)
  assert.equal(me.status(), 401)
})
