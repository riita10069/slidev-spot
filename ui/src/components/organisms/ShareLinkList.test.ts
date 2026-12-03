import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { sampleLinks } from '../../test/fake-deck-api'
import ShareLinkList from './ShareLinkList.vue'

describe('ShareLinkList', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('lists when each link expires, what it shows, and revokes after asking', async () => {
    const list = mount(ShareLinkList, { props: { links: sampleLinks }, attachTo: document.body })
    const rows = list.findAll('li.row')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.get('time.expires').attributes('datetime')).toBe('2026-12-07T09:00:00Z')
    expect(rows[0]!.get('time.expires').text()).toMatch(/^Expires /)
    expect(rows[0]!.get('time.created').text()).toMatch(/^Created /)
    expect(rows.map((r) => r.get('.kind').text())).toEqual(['Version 2', 'Latest version'])
    expect(rows[1]!.get('button.ask').attributes('aria-label')).toMatch(/^Revoke the link \(Latest version\) that expires /)
    await rows[0]!.get('button.ask').trigger('click')
    await flushPromises()
    expect(list.emitted('revoke')).toBeUndefined()
    await list.get('button.confirm').trigger('click')
    expect(list.emitted('revoke')).toEqual([[sampleLinks[0]]])
  })

  it('names what each link shows in Japanese', () => {
    document.documentElement.lang = 'ja'
    const list = mount(ShareLinkList, { props: { links: sampleLinks } })
    expect(list.findAll('.kind').map((k) => k.text())).toEqual(['版 2', '最新の版'])
  })

  it('says when there are none', () => {
    const list = mount(ShareLinkList, { props: { links: [] } })
    expect(list.text()).toBe('No active links.')
  })

  it('disables a link being revoked', () => {
    const list = mount(ShareLinkList, { props: { links: sampleLinks, pendingIds: [1] } })
    expect(list.findAll('button.ask').map((b) => b.attributes('disabled') !== undefined)).toEqual([false, true])
  })
})
