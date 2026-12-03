import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import DeckFrame from './DeckFrame.vue'

const src = 'http://127.0.0.1:3001/?spot_grant=g'

function frame(lang = 'en') {
  document.documentElement.lang = lang
  return mount(DeckFrame, { props: { src, title: 'Q4 plan' }, attachTo: document.body })
}

describe('DeckFrame', () => {
  afterEach(() => {
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('frames the deck with only scripts and its own origin allowed', () => {
    const iframe = frame().get('iframe')
    expect(iframe.attributes('src')).toBe(src)
    expect(iframe.attributes('title')).toBe('Q4 plan')
    expect(iframe.attributes('sandbox')).toBe('allow-scripts allow-same-origin')
    expect(iframe.attributes('allow')).toBe('fullscreen; screen-wake-lock')
  })

  it('puts the notice above the title row and the below slot under the key hint, both as wide as the stage', () => {
    const w = mount(DeckFrame, {
      props: { src, title: 'Q4 plan' },
      slots: { notice: '<p id="n">Old version</p>', heading: '<h1>Q4 plan</h1>', below: '<p id="b">Versions</p>' },
    })
    const children = [...w.element.children].map((c) => c.className)
    expect(children).toEqual(['notice', 'top', 'stage', 'keys', 'below'])
    expect(w.get('.notice #n').text()).toBe('Old version')
    expect(w.get('.below #b').text()).toBe('Versions')
  })

  it('leaves out the notice and below wrappers when nothing fills them', () => {
    const w = frame()
    expect(w.find('.notice').exists()).toBe(false)
    expect(w.find('.below').exists()).toBe(false)
  })

  it('moves focus into the frame when it loads', async () => {
    const iframe = frame().get('iframe')
    expect(document.activeElement).not.toBe(iframe.element)
    await iframe.trigger('load')
    expect(document.activeElement).toBe(iframe.element)
  })

  it('puts the frame in full screen and keeps focus in it', async () => {
    const w = frame()
    const iframe = w.get('iframe').element as HTMLIFrameElement
    iframe.requestFullscreen = vi.fn(async () => {})
    const button = w.get('button.full-screen')
    expect(button.text()).toBe('Full screen')
    await button.trigger('click')
    await Promise.resolve()
    expect(iframe.requestFullscreen).toHaveBeenCalledOnce()
    expect(document.activeElement).toBe(iframe)
  })

  it('stays framed when full screen is refused', async () => {
    const w = frame()
    const iframe = w.get('iframe').element as HTMLIFrameElement
    iframe.requestFullscreen = vi.fn(async () => {
      throw new TypeError('denied')
    })
    await w.get('button.full-screen').trigger('click')
    await Promise.resolve()
    expect(iframe.requestFullscreen).toHaveBeenCalledOnce()
    expect(document.activeElement).not.toBe(iframe)
  })

  it('speaks Japanese', () => {
    const w = frame('ja')
    expect(w.get('button.full-screen').text()).toBe('全画面')
    expect(w.text()).toContain('矢印キー')
  })
})
