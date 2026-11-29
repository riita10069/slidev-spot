import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { aiko, aikoSSO, ben, idpGroup, kenji, root } from '../../test/admin-fixtures'
import GroupCard from './GroupCard.vue'

describe('GroupCard', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('shows an IdP group read-only: a badge, a hint and no controls', () => {
    const card = mount(GroupCard, { props: { group: idpGroup, users: [aiko, aikoSSO, ben, kenji, root] } })
    expect(card.get('.idp').text()).toBe('From IdP')
    expect(card.get('.hint').text()).toBe('Members come from the identity provider each time they sign in.')
    expect(card.findAll('.member-name').map((m) => m.text())).toEqual(['aiko', 'ben@example.com'])
    expect(card.find('.member-sso').exists()).toBe(false)
    expect(card.findAll('button')).toHaveLength(0)
    expect(card.find('select').exists()).toBe(false)
    expect(card.find('form').exists()).toBe(false)
    expect(card.text()).not.toContain('Everyone is already a member.')
  })

  it('says From IdP in Japanese', () => {
    document.documentElement.lang = 'ja'
    const card = mount(GroupCard, { props: { group: idpGroup, users: [] } })
    expect(card.get('.idp').text()).toBe('IdP から')
  })

  it('keeps a local group editable, and its picker lists SSO users as such', () => {
    const group = { id: 10, name: 'Design', source: 'local' as const, members: [kenji] }
    const card = mount(GroupCard, { props: { group, users: [aiko, aikoSSO, kenji, root] } })
    expect(card.find('.idp').exists()).toBe(false)
    expect(card.find('.hint').exists()).toBe(false)
    expect(card.find('button.ask').exists()).toBe(true)
    expect(card.find('.member-remove').exists()).toBe(true)
    expect(card.findAll('option:not([disabled])').map((o) => o.text())).toEqual(['aiko', 'aiko (SSO)', 'root'])
  })

  it('tags an SSO member and names the account in its remove button', () => {
    const group = { id: 10, name: 'Design', source: 'local' as const, members: [aiko, aikoSSO] }
    const card = mount(GroupCard, { props: { group, users: [aiko, aikoSSO] } })
    const chips = card.findAll('.member')
    expect(chips.map((c) => c.find('.member-sso').exists())).toEqual([false, true])
    expect(chips.map((c) => c.get('.member-remove').attributes('aria-label'))).toEqual([
      'Remove aiko from Design',
      'Remove aiko (SSO) from Design',
    ])
  })
})
