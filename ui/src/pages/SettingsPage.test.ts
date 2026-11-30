import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { createAppRouter } from '../router'
import { currentUser } from '../session'
import { aiko } from '../test/admin-fixtures'
import { apiError, json, mockFetch } from '../test/fetch'

const noContent = () => new Response(null, { status: 204 })

const laptop = { id: 3, name: 'laptop', createdAt: '2026-11-30T09:12:00Z' }
const mcp = { id: 1, name: 'MCP', createdAt: '2026-10-02T08:05:00Z' }
const raw = 'ssp_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ'

async function settings(routes: Parameters<typeof mockFetch>[0]) {
  const calls = mockFetch({ 'GET /api/me': () => json(200, aiko), ...routes })
  const router = createAppRouter(createMemoryHistory())
  const app = mount(App, { global: { plugins: [router] }, attachTo: document.body })
  await router.push('/settings')
  // The page's code loads lazily, which can take longer than a flush.
  await vi.waitFor(() => expect(app.find('#settings-tokens-title').exists()).toBe(true))
  await flushPromises()
  return { calls, router, app }
}

const names = (app: VueWrapper) => app.findAll('.token-list .name').map((n) => n.text())
const publishLines = (app: VueWrapper) => app.findAll('.publish-commands code .text').map((c) => c.text())
const linesFor = (token: string) => [
  'export SLIDEV_SPOT_URL=http://localhost:3000',
  `export SLIDEV_SPOT_TOKEN=${token}`,
  'npx http://localhost:3000/cli/slidev-spot.tgz publish .',
]

function row(app: VueWrapper, name: string) {
  const r = app.findAll('li.row').find((li) => li.get('.name').text() === name)
  if (!r) throw new Error(`no row for ${name}`)
  return r
}

describe('SettingsPage', () => {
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
    document.body.innerHTML = ''
  })

  it('lists the tokens with when they were created, and never a token', async () => {
    ;({ app } = await settings({ 'GET /api/tokens': () => json(200, { tokens: [laptop, mcp] }) }))
    expect(app.get('h1').text()).toBe('Settings')
    expect(names(app)).toEqual(['laptop', 'MCP'])
    const when = row(app, 'laptop').get('time')
    expect(when.attributes('datetime')).toBe('2026-11-30T09:12:00Z')
    expect(when.text()).toMatch(/^Created .*2026/)
    expect(row(app, 'laptop').get('button.ask').text()).toBe('Revoke')
    expect(row(app, 'laptop').get('button.ask').attributes('aria-label')).toBe('Revoke the token laptop')
    expect(app.find('.callout').exists()).toBe(false)
  })

  it('shows how to publish from the terminal with this origin, and never npx slidev-spot', async () => {
    ;({ app } = await settings({ 'GET /api/tokens': () => json(200, { tokens: [laptop] }) }))
    expect(window.location.origin).toBe('http://localhost:3000')
    expect(app.get('#settings-publish-title').text()).toBe('Publish from your terminal')
    expect(app.get('.publish .lead').text()).toContain("Run these lines in your Slidev deck's folder")
    expect(publishLines(app)).toEqual(linesFor('<token>'))
    expect(app.html()).not.toContain('npx slidev-spot')
  })

  it('shows the publish section in Japanese', async () => {
    document.documentElement.lang = 'ja'
    ;({ app } = await settings({ 'GET /api/tokens': () => json(200, { tokens: [] }) }))
    expect(app.get('#settings-publish-title').text()).toBe('ターミナルから置く')
    expect(app.get('.publish .lead').text()).toContain('2 行目にあなたのトークンを入れて実行します')
    expect(publishLines(app)).toEqual(linesFor('<token>'))
  })

  it('says so when there are no tokens', async () => {
    ;({ app } = await settings({ 'GET /api/tokens': () => json(200, { tokens: [] }) }))
    expect(app.get('.token-list .empty').text()).toBe('No tokens yet. Create one to publish from your terminal.')
  })

  it('shows a load failure', async () => {
    ;({ app } = await settings({ 'GET /api/tokens': () => apiError(500, 'internal') }))
    expect(app.get('[role="alert"]').text()).toBe('Something went wrong. Try again.')
    expect(app.find('form').exists()).toBe(false)
  })

  it('creates a token and shows it once', async () => {
    const { calls, app: a } = await settings({
      'GET /api/tokens': () => json(200, { tokens: [mcp] }),
      'POST /api/tokens': () => json(201, { ...laptop, token: raw }),
    })
    app = a
    await app.get('#new-token-name').setValue('laptop')
    await app.get('form').trigger('submit')
    await flushPromises()
    const post = calls.find((c) => c.method === 'POST')!
    expect(post.path).toBe('/api/tokens')
    expect(JSON.parse(post.init.body as string)).toEqual({ name: 'laptop' })
    // Newest first, as the API lists them.
    expect(names(app)).toEqual(['laptop', 'MCP'])
    const callout = app.get('.callout')
    expect(callout.get('h3').text()).toBe('Your new token "laptop"')
    expect(callout.text()).toContain('It will not be shown again.')
    expect(callout.get('.code').text()).toBe(raw)
    expect(callout.find('.prompt').exists()).toBe(false)
    expect(callout.get('button.copy').attributes('aria-label')).toBe('Copy the token')
    expect(document.activeElement?.id).toBe('new-token-title')
    expect((app.get('#new-token-name').element as HTMLInputElement).value).toBe('')
    // The list row has the name, not the token; the publish lines carry it
    // while the callout shows it.
    expect(app.get('.token-list').text()).not.toContain(raw)
    expect(publishLines(app)).toEqual(linesFor(raw))

    await callout.get('button.dismiss').trigger('click')
    await flushPromises()
    expect(app.find('.callout').exists()).toBe(false)
    expect(app.html()).not.toContain(raw)
    expect(publishLines(app)).toEqual(linesFor('<token>'))
    expect(document.activeElement?.id).toBe('new-token-name')
  })

  it.each([
    ['invalid_token_name', 400, 'Use 1 to 64 characters without control characters for the token name.'],
    ['internal', 500, 'Something went wrong. Try again.'],
  ])('shows %s in the form and keeps what was typed', async (code, status, message) => {
    ;({ app } = await settings({
      'GET /api/tokens': () => json(200, { tokens: [] }),
      'POST /api/tokens': () => apiError(status, code),
    }))
    await app.get('#new-token-name').setValue('  ')
    await app.get('form').trigger('submit')
    await flushPromises()
    expect(app.get('form [role="alert"]').text()).toBe(message)
    expect((app.get('#new-token-name').element as HTMLInputElement).value).toBe('  ')
    expect(app.find('.callout').exists()).toBe(false)
  })

  it('shows the name error in Japanese', async () => {
    document.documentElement.lang = 'ja'
    ;({ app } = await settings({
      'GET /api/tokens': () => json(200, { tokens: [] }),
      'POST /api/tokens': () => apiError(400, 'invalid_token_name'),
    }))
    expect(app.get('h1').text()).toBe('設定')
    await app.get('#new-token-name').setValue('x'.repeat(65))
    await app.get('form').trigger('submit')
    await flushPromises()
    expect(app.get('form [role="alert"]').text()).toBe(
      'トークンの名前は、制御文字を含まない 1〜64 文字にしてください。',
    )
  })

  it('revokes a token only after the confirm step, and says so', async () => {
    const { calls, app: a } = await settings({
      'GET /api/tokens': () => json(200, { tokens: [laptop, mcp] }),
      'DELETE /api/tokens/3': noContent,
    })
    app = a
    const r = row(app, 'laptop')
    await r.get('button.ask').trigger('click')
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)
    expect(r.get('button.confirm').text()).toBe('Revoke for good')
    await r.get('button.confirm').trigger('click')
    await flushPromises()
    expect(calls.filter((c) => c.method === 'DELETE').map((c) => c.path)).toEqual(['/api/tokens/3'])
    expect(names(app)).toEqual(['MCP'])
    expect(app.get('[role="status"]').text()).toBe('Revoked the token laptop.')
    expect(document.activeElement?.id).toBe('settings-tokens-list')
  })

  it('hides the new token when it is revoked', async () => {
    ;({ app } = await settings({
      'GET /api/tokens': () => json(200, { tokens: [] }),
      'POST /api/tokens': () => json(201, { ...laptop, token: raw }),
      'DELETE /api/tokens/3': noContent,
    }))
    await app.get('#new-token-name').setValue('laptop')
    await app.get('form').trigger('submit')
    await flushPromises()
    expect(app.find('.callout').exists()).toBe(true)
    await row(app, 'laptop').get('button.ask').trigger('click')
    await row(app, 'laptop').get('button.confirm').trigger('click')
    await flushPromises()
    expect(app.find('.callout').exists()).toBe(false)
    expect(app.find('.token-list .empty').exists()).toBe(true)
    expect(publishLines(app)).toEqual(linesFor('<token>'))
  })

  it('reloads the list when the token is already gone', async () => {
    let listed = [laptop, mcp]
    const { calls, app: a } = await settings({
      'GET /api/tokens': () => json(200, { tokens: listed }),
      'DELETE /api/tokens/3': () => apiError(404, 'not_found'),
    })
    app = a
    listed = [mcp]
    await row(app, 'laptop').get('button.ask').trigger('click')
    await row(app, 'laptop').get('button.confirm').trigger('click')
    await flushPromises()
    expect(app.get('.notice [role="alert"]').text()).toBe(
      'That token is already gone. The list has been refreshed.',
    )
    expect(calls.filter((c) => c.path === '/api/tokens' && c.method === 'GET')).toHaveLength(2)
    expect(names(app)).toEqual(['MCP'])
  })

  it('keeps the row and shows the error when a revoke fails', async () => {
    ;({ app } = await settings({
      'GET /api/tokens': () => json(200, { tokens: [laptop] }),
      'DELETE /api/tokens/3': () => apiError(500, 'internal'),
    }))
    await row(app, 'laptop').get('button.ask').trigger('click')
    await row(app, 'laptop').get('button.confirm').trigger('click')
    await flushPromises()
    expect(app.get('.notice [role="alert"]').text()).toBe('Something went wrong. Try again.')
    expect(names(app)).toEqual(['laptop'])
    expect(row(app, 'laptop').get('button.ask').attributes('disabled')).toBeUndefined()
  })
})
