import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import HomePage from './HomePage.vue'

describe('HomePage', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('shows the product name and the English empty state', () => {
    document.documentElement.lang = 'en'
    const page = mount(HomePage)
    expect(page.find('header').text()).toContain('slidev-spot')
    expect(page.find('h1').text()).toBe('Decks')
    expect(page.find('h2').text()).toBe('No decks yet')
    expect(page.text()).toContain('Publish a Slidev deck from your terminal')
    expect(page.find('code').text()).toContain('npx slidev-spot publish')
    expect(page.find('button').text()).toBe('Copy')
  })

  it('shows the Japanese empty state when lang is ja', () => {
    document.documentElement.lang = 'ja'
    const page = mount(HomePage)
    expect(page.find('header').text()).toContain('slidev-spot')
    expect(page.find('h1').text()).toBe('資料')
    expect(page.find('h2').text()).toBe('まだ資料がありません')
    expect(page.text()).toContain('ターミナルから Slidev の資料を置く')
    expect(page.find('code').text()).toContain('npx slidev-spot publish')
    expect(page.find('button').text()).toBe('コピー')
  })
})
