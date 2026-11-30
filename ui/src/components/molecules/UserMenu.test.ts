import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import UserMenu from './UserMenu.vue'

function menu(props: { username: string; isAdmin?: boolean }, lang = 'en') {
  document.documentElement.lang = lang
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:rest(.*)*', component: { render: () => null } }],
  })
  return mount(UserMenu, { props, global: { plugins: [router] } })
}

const links = (w: ReturnType<typeof menu>) =>
  w.findAll('a.nav-link').map((a) => [a.text(), a.attributes('href')])

describe('UserMenu', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('links everyone to Settings', () => {
    expect(links(menu({ username: 'aiko' }))).toEqual([['Settings', '/settings']])
  })

  it('links an admin to Admin as well', () => {
    expect(links(menu({ username: 'root', isAdmin: true }))).toEqual([
      ['Admin', '/admin'],
      ['Settings', '/settings'],
    ])
  })

  it('names the links in Japanese', () => {
    expect(links(menu({ username: 'root', isAdmin: true }, 'ja'))).toEqual([
      ['管理', '/admin'],
      ['設定', '/settings'],
    ])
  })
})
