import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { sampleClients } from '../../test/fake-mcp-api'
import McpClientList from './McpClientList.vue'

describe('McpClientList', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('lists each client with when it was approved', () => {
    const list = mount(McpClientList, { props: { clients: sampleClients } })
    expect(list.classes()).toContain('mcp-client-list')
    const rows = list.findAll('li.row')
    expect(rows.map((r) => r.get('.name').text())).toEqual(sampleClients.map((c) => c.name))
    const when = rows[0]!.get('time.when')
    expect(when.attributes('datetime')).toBe('2026-11-30T09:12:00Z')
    expect(when.text()).toMatch(/^Approved .*2026/)
    const ask = rows[0]!.get('.revoke button.ask')
    expect(ask.text()).toBe('Revoke')
    expect(ask.attributes('aria-label')).toBe('Revoke the MCP client formica-playbook')
    expect(list.find('.empty').exists()).toBe(false)
  })

  it('shows the raw value when the date cannot be read', () => {
    const odd = { id: 'c_x', name: 'odd', approvedAt: 'yesterday' }
    const list = mount(McpClientList, { props: { clients: [odd] } })
    expect(list.get('time.when').text()).toBe('Approved yesterday')
  })

  it('emits revoke only after the confirm step', async () => {
    const list = mount(McpClientList, { props: { clients: sampleClients }, attachTo: document.body })
    const second = list.findAll('li.row')[1]!
    await second.get('button.ask').trigger('click')
    await flushPromises()
    expect(list.emitted('revoke')).toBeUndefined()
    const confirm = second.get('button.confirm')
    expect(confirm.text()).toBe('Revoke for good')
    await confirm.trigger('click')
    expect(list.emitted('revoke')).toEqual([[sampleClients[1]]])
  })

  it('disables a client being revoked', () => {
    const list = mount(McpClientList, { props: { clients: sampleClients, pendingIds: [sampleClients[0]!.id] } })
    expect(list.findAll('button.ask').map((b) => b.attributes('disabled') !== undefined)).toEqual([
      true,
      false,
      false,
    ])
  })

  it('says when there are none', () => {
    const list = mount(McpClientList, { props: { clients: [] } })
    expect(list.find('li.row').exists()).toBe(false)
    expect(list.get('p.empty').text()).toBe('No MCP clients yet. Add the server URL above to one to connect it.')
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    const list = mount(McpClientList, { props: { clients: sampleClients }, attachTo: document.body })
    const first = list.findAll('li.row')[0]!
    expect(first.get('time.when').text()).toMatch(/2026.* に許可$/)
    const ask = first.get('button.ask')
    expect(ask.text()).toBe('無効にする')
    expect(ask.attributes('aria-label')).toBe('MCP クライアント「formica-playbook」を無効にする')
    await ask.trigger('click')
    await flushPromises()
    expect(first.get('button.confirm').text()).toBe('完全に無効にする')

    const empty = mount(McpClientList, { props: { clients: [] } })
    expect(empty.get('p.empty').text()).toBe(
      'まだ MCP クライアントがありません。上の URL を MCP クライアントに入れるとつながります。',
    )
  })
})
