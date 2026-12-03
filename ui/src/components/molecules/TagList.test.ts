import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import TagList from './TagList.vue'

async function tagList(tags: string[], lang = 'en') {
  document.documentElement.lang = lang
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:rest(.*)*', component: { render: () => null } }],
  })
  const w = mount(TagList, { props: { tags }, global: { plugins: [router] } })
  return { w, router }
}

describe('TagList', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('links every tag to Home filtered by it', async () => {
    const { w } = await tagList(['sales', '導入', 'a&b c'])
    expect(w.get('ul').attributes('aria-label')).toBe('Tags')
    expect(w.findAll('li a.tag').map((a) => [a.text(), a.attributes('href')])).toEqual([
      ['sales', '/?tag=sales'],
      ['導入', '/?tag=%E5%B0%8E%E5%85%A5'],
      ['a&b c', '/?tag=a%26b+c'],
    ])
  })

  it('only shows the tags when plain, with nothing to open', async () => {
    document.documentElement.lang = 'en'
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/:rest(.*)*', component: { render: () => null } }],
    })
    const w = mount(TagList, { props: { tags: ['sales', '導入'], plain: true }, global: { plugins: [router] } })
    expect(w.get('ul').attributes('aria-label')).toBe('Tags')
    expect(w.findAll('li .tag').map((t) => t.text())).toEqual(['sales', '導入'])
    expect(w.find('a').exists()).toBe(false)
  })

  it('opens the tag with the router', async () => {
    const { w, router } = await tagList(['導入'])
    await w.get('a.tag').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/')
    expect(router.currentRoute.value.query).toEqual({ tag: '導入' })
  })

  it('marks only the tag Home is filtered by as current', async () => {
    const { w, router } = await tagList(['sales', '導入'])
    await router.push('/')
    expect(w.findAll('a[aria-current]')).toHaveLength(0)
    await router.push({ path: '/', query: { tag: '導入' } })
    expect(w.findAll('a').map((a) => a.attributes('aria-current'))).toEqual([undefined, 'page'])
    await router.push({ path: '/decks/x', query: { tag: '導入' } })
    expect(w.findAll('a[aria-current]')).toHaveLength(0)
  })

  it('names the list in Japanese', async () => {
    const { w } = await tagList(['sales'], 'ja')
    expect(w.get('ul').attributes('aria-label')).toBe('タグ')
  })

  it('shows nothing for no tags', async () => {
    const { w } = await tagList([])
    expect(w.find('ul').exists()).toBe(false)
  })
})
