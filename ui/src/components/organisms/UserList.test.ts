import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { aiko, aikoSSO, root } from '../../test/admin-fixtures'
import UserList from './UserList.vue'

describe('UserList', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('tags SSO users, so two accounts with one username are told apart', () => {
    const list = mount(UserList, { props: { users: [aiko, aikoSSO, root], currentUserId: root.id } })
    const rows = list.findAll('li.row')
    expect(rows.map((r) => r.get('.username').text())).toEqual(['aiko', 'aiko', 'root'])
    expect(rows.map((r) => r.find('.sso').exists())).toEqual([false, true, false])
    expect(rows[1]!.findAll('.tags > span').map((t) => t.text())).toEqual(['User', 'SSO'])
  })
})
