import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import type { KpiWeek } from '../../api/client'
import { busyKpiWeeks, emptyKpiWeeks, kpiWeeks } from '../../test/admin-fixtures'
import KpiTable from './KpiTable.vue'

function show(weeks: KpiWeek[]) {
  return mount(KpiTable, { props: { weeks }, attachTo: document.body })
}

// The body rows as text: [week, ...every cell].
function rows(w: ReturnType<typeof show>) {
  return w.findAll('tbody tr').map((r) => [r.get('th .start').text(), ...r.findAll('td').map((td) => td.text())])
}

describe('KpiTable', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('shows the newest week first with the three KPIs before the counts', () => {
    const w = show(kpiWeeks)
    expect(w.get('caption').text()).toBe('Operations per week, newest first')
    const [top, sub] = w.findAll('thead tr')
    expect(top!.findAll('th').map((th) => th.text())).toEqual([
      'Week',
      'Decks published',
      'Deck openings',
      'AI client share',
      'Operations',
      'Publish',
      'Open',
      'Search',
      'Visibility',
      'Restore',
      'Delete',
    ])
    expect(top!.findAll('th.kind').every((th) => th.attributes('colspan') === '3')).toBe(true)
    expect(sub!.findAll('th').map((th) => th.text())).toEqual(Array(6).fill(['Screen', 'CLI', 'MCP']).flat())

    const body = w.findAll('tbody tr')
    expect(body).toHaveLength(12)
    expect(body.map((r) => r.get('th .key').text())).toEqual(
      [...kpiWeeks].reverse().map((k) => k.week),
    )
    const newest = kpiWeeks[11]!
    expect(rows(w)[0]).toEqual([
      'Nov 23, 2026',
      String(newest.decks_published),
      String(newest.decks_opened),
      '46.8%',
      String(newest.operations),
      ...['publish', 'open', 'search', 'visibility', 'restore', 'delete'].flatMap((k) =>
        ['screen', 'cli', 'mcp'].map((e) => String(newest.counts[k as 'open'][e as 'cli'])),
      ),
    ])
    // Only the current week, the last one sent, is marked.
    expect(w.findAll('.this-week').map((s) => s.text())).toEqual(['This week'])
    expect(body[0]!.find('.this-week').exists()).toBe(true)
    // The cells are row- and column-headed for screen readers.
    expect(body.every((r) => r.get('th').attributes('scope') === 'row')).toBe(true)
    expect(w.get('.scroll').attributes('aria-labelledby')).toBe(w.get('caption').attributes('id'))
    expect(w.get('.note').text()).toContain('AI client share is the part of the operations')
  })

  it('writes a week with no operations as a dash, not 0%', () => {
    const w = show(kpiWeeks)
    const quiet = w.findAll('tbody tr').find((r) => r.get('th .key').text() === kpiWeeks[5]!.week)!
    expect(quiet.get('td.share').text()).toBe('—')
    expect(quiet.get('td.operations').text()).toBe('0')
    expect(quiet.findAll('td.count.zero')).toHaveLength(18)
  })

  it('groups the digits of large numbers', () => {
    const w = show(busyKpiWeeks)
    expect(w.get('td.opened').text()).toBe('14,936')
    expect(w.get('td.operations').text()).toBe('25,222')
    expect(w.get('td.open-screen').text()).toBe('10,422')
    expect(w.get('td.share').text()).toBe('47.9%')
  })

  it.each([
    ['every week is zero', emptyKpiWeeks],
    ['there are no weeks', []],
  ])('says nothing was counted when %s', (_, weeks) => {
    const w = show(weeks)
    expect(w.find('table').exists()).toBe(false)
    expect(w.get('.empty-title').text()).toBe('Nothing counted yet.')
    expect(w.get('.empty-hint').text()).toContain('by week and by screen, CLI or MCP')
  })

  it('speaks Japanese', () => {
    document.documentElement.lang = 'ja'
    const w = show(kpiWeeks)
    expect(w.findAll('thead tr')[0]!.findAll('th').map((th) => th.text())).toEqual([
      '週',
      '置かれた資料',
      '開かれた回数',
      'AI クライアントの割合',
      '操作の合計',
      '置く',
      '開く',
      '検索',
      '見せる範囲',
      '版を戻す',
      '削除',
    ])
    expect(w.findAll('thead tr')[1]!.findAll('th').slice(0, 3).map((th) => th.text())).toEqual(['画面', 'CLI', 'MCP'])
    expect(rows(w)[0]![0]).toBe('2026/11/23')
    expect(w.get('.this-week').text()).toBe('今週')
    expect(show(emptyKpiWeeks).get('.empty-title').text()).toBe('まだ何も数えていません。')
  })
})
