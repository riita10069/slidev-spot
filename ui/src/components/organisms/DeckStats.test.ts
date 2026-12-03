import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { noStats, sampleStats, sampleVersions } from '../../test/fake-deck-api'
import { apiError, json, mockFetch } from '../../test/fetch'
import DeckStats from './DeckStats.vue'

const deckId = '3f9c2a1b7d4e5a60'
const tz = -new Date().getTimezoneOffset()
const statsPath = (query = '') => `/api/decks/${deckId}/stats?${query}tz=${tz}`

function show() {
  return mount(DeckStats, { props: { deckId, versions: sampleVersions }, attachTo: document.body })
}

// The visually hidden table of the chart under a heading: [label, value] rows.
function table(w: ReturnType<typeof show>, chart: string) {
  return w.findAll(`.chart.${chart} tbody tr`).map((r) => [r.get('th').text(), r.get('td').text()])
}

describe('DeckStats', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('shows the total, the opens of each day and how far the views got', async () => {
    const calls = mockFetch({ [`GET ${statsPath()}`]: () => json(200, sampleStats) })
    const w = show()
    expect(w.get('.loading').text()).toBe('Loading the views…')
    await flushPromises()
    expect(calls.map((c) => c.path)).toEqual([statsPath()])
    expect(w.get('h2').text()).toBe('Views')
    expect(w.get('.total-number').text()).toBe('96')
    expect(w.get('.total-label').text()).toBe('Opens, all time')

    expect(w.get('.chart.days h3').text()).toBe('Opens per day, last 30 days')
    expect(w.get('.chart.days caption').text()).toBe('Opens per day, last 30 days')
    expect(w.findAll('.chart.days thead th').map((th) => th.text())).toEqual(['Day', 'Opens'])
    const days = table(w, 'days')
    expect(days).toHaveLength(30)
    expect(days[0]).toEqual(['Nov 1, 2026', '0'])
    expect(days[28]).toEqual(['Nov 29, 2026', '12'])
    expect(w.findAll('.chart.days .bar')).toHaveLength(30)
    // The tallest bar is the busiest day; the scale runs from 0 to it.
    expect(w.findAll('.chart.days .bar')[28]!.attributes('style')).toContain('height: 100%')
    expect(w.findAll('.chart.days .scale span').map((s) => s.text())).toEqual(['12', '0'])
    expect(w.findAll('.chart.days .tick').map((s) => s.text())).toEqual(['11/1', '11/6', '11/11', '11/16', '11/21', '11/26'])

    expect(w.get('.chart.pages h3').text()).toBe('How far viewers got')
    expect(w.findAll('.chart.pages thead th').map((th) => th.text())).toEqual(['Page', 'Views'])
    const pages = table(w, 'pages')
    expect(pages[0]).toEqual(['1', '96'])
    expect(pages[11]).toEqual(['12', '20'])
    expect(w.findAll('.chart.pages .tick').map((s) => s.text())).toEqual(
      Array.from({ length: 12 }, (_, i) => String(i + 1)),
    )
    // The drawing is for the eye only; the table speaks.
    expect(w.findAll('.plot').every((p) => p.attributes('aria-hidden') === 'true')).toBe(true)
  })

  it('asks again for one version or without the owner\'s own views', async () => {
    const calls = mockFetch({
      [`GET ${statsPath()}`]: () => json(200, sampleStats),
      [`GET ${statsPath('version=2&')}`]: () => json(200, { ...sampleStats, total: 30 }),
      [`GET ${statsPath('version=2&excludeOwn=1&')}`]: () => json(200, { ...sampleStats, total: 24 }),
      [`GET ${statsPath('excludeOwn=1&')}`]: () => json(200, { ...sampleStats, total: 77 }),
    })
    const w = show()
    await flushPromises()
    const select = w.get('select')
    expect(select.findAll('option').map((o) => [o.attributes('value'), o.text()])).toEqual([
      ['', 'All versions'],
      ['3', 'Version 3'],
      ['2', 'Version 2'],
      ['1', 'Version 1'],
    ])
    expect(w.get(`label[for="${select.attributes('id')}"]`).text()).toBe('Version')
    await select.setValue('2')
    await flushPromises()
    expect(w.get('.total-number').text()).toBe('30')
    const box = w.get('input[type="checkbox"]')
    expect(w.get(`label[for="${box.attributes('id')}"]`).text()).toBe('Exclude my own views')
    await box.setValue(true)
    await flushPromises()
    expect(w.get('.total-number').text()).toBe('24')
    await select.setValue('')
    await flushPromises()
    expect(w.get('.total-number').text()).toBe('77')
    expect(calls.map((c) => c.path)).toEqual([
      statsPath(),
      statsPath('version=2&'),
      statsPath('version=2&excludeOwn=1&'),
      statsPath('excludeOwn=1&'),
    ])
  })

  it('shows only the newest answer when the choices change during a load', async () => {
    let release = () => {}
    mockFetch({
      [`GET ${statsPath()}`]: () => new Promise((r) => (release = () => r(json(200, { ...sampleStats, total: 1 })))),
      [`GET ${statsPath('excludeOwn=1&')}`]: () => json(200, { ...sampleStats, total: 2 }),
    })
    const w = show()
    await w.get('input[type="checkbox"]').setValue(true)
    await flushPromises()
    release()
    await flushPromises()
    expect(w.get('.total-number').text()).toBe('2')
  })

  it('says so when there are no views yet', async () => {
    mockFetch({ [`GET ${statsPath()}`]: () => json(200, noStats) })
    const w = show()
    await flushPromises()
    expect(w.get('.empty-title').text()).toBe('No views yet.')
    expect(w.find('.chart').exists()).toBe(false)
    // The choices stay, to look at another version.
    expect(w.find('select').exists()).toBe(true)
  })

  it('offers a retry when the views do not load', async () => {
    let fail = true
    mockFetch({ [`GET ${statsPath()}`]: () => (fail ? apiError(500, 'internal') : json(200, sampleStats)) })
    const w = show()
    await flushPromises()
    expect(w.get('.failed [role="alert"]').text()).toBe('Could not load the views.')
    expect(w.find('.chart').exists()).toBe(false)
    fail = false
    await w.get('button.retry-stats').trigger('click')
    await flushPromises()
    expect(w.find('.failed').exists()).toBe(false)
    expect(w.get('.total-number').text()).toBe('96')
  })

  it('speaks Japanese', async () => {
    document.documentElement.lang = 'ja'
    mockFetch({ [`GET ${statsPath()}`]: () => json(200, sampleStats) })
    const w = show()
    await flushPromises()
    expect(w.get('h2').text()).toBe('閲覧')
    expect(w.get('.total-label').text()).toBe('これまでに開かれた回数')
    expect(w.get('option').text()).toBe('すべての版')
    expect(w.get('.app-checkbox').text()).toBe('自分の閲覧を除く')
    expect(w.get('.chart.days h3').text()).toBe('日ごとの開かれた回数（直近 30 日）')
    expect(w.get('.chart.pages h3').text()).toBe('どこまで見られたか')
    expect(table(w, 'days')[0]).toEqual(['2026/11/01', '0'])
  })
})
