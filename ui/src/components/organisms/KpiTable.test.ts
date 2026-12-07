import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import type { KpiWeek } from '../../api/client'
import { busyKpiWeeks, emptyKpiWeeks, kpiWeeks } from '../../test/admin-fixtures'
import KpiTable from './KpiTable.vue'

function show(weeks: KpiWeek[]) {
  return mount(KpiTable, { props: { weeks }, attachTo: document.body })
}
type Shown = ReturnType<typeof show>

const kinds = ['publish', 'open', 'search', 'visibility', 'restore', 'delete'] as const
const entries = ['screen', 'cli', 'mcp'] as const

// The week rows as text: [week, ...every cell].
function rows(w: Shown) {
  return w.findAll('tbody tr.week-row').map((r) => [r.get('th .start').text(), ...r.findAll('td').map((td) => td.text())])
}

function row(w: Shown, week: string) {
  return w.findAll('tbody tr.week-row').find((r) => r.get('th .key').text() === week)!
}

// The row that a week's button names in aria-controls.
function detail(w: Shown, week: string) {
  const button = row(w, week).get('button.toggle')
  return w.get(`[id="${button.attributes('aria-controls')}"]`)
}

// v-show hides with an inline display: none.
const shown = (el: { attributes: (k: string) => string | undefined }) =>
  !(el.attributes('style') ?? '').includes('display: none')

describe('KpiTable', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
    document.body.innerHTML = ''
  })

  it('shows the newest week first with the three KPIs and the total in five columns', () => {
    const w = show(kpiWeeks)
    expect(w.get('caption').text()).toBe('Operations per week, newest first')
    const head = w.findAll('thead tr')
    expect(head).toHaveLength(1)
    expect(head[0]!.findAll('th').map((th) => th.text())).toEqual([
      'Week',
      'Decks published',
      'Deck openings',
      'AI client share',
      'Operations',
    ])

    const body = w.findAll('tbody tr.week-row')
    expect(body).toHaveLength(12)
    expect(body.map((r) => r.get('th .key').text())).toEqual([...kpiWeeks].reverse().map((k) => k.week))
    const newest = kpiWeeks[11]!
    expect(rows(w)[0]).toEqual([
      'Nov 23, 2026',
      String(newest.decksPublished),
      String(newest.decksOpened),
      '46.8%',
      String(newest.operations),
    ])
    // Only the current week, the last one sent, is marked.
    expect(w.findAll('.this-week').map((s) => s.text())).toEqual(['This week'])
    expect(body[0]!.find('.this-week').exists()).toBe(true)
    // The cells are row- and column-headed for screen readers.
    expect(body.every((r) => r.get('th').attributes('scope') === 'row')).toBe(true)
    expect(w.get('.scroll').attributes('aria-labelledby')).toBe(w.get('caption').attributes('id'))
    expect(w.get('.note').text()).toContain('AI client share is the part of the operations')
  })

  it('opens the newest week with operations at its counts by kind and entry point', () => {
    const w = show(kpiWeeks)
    const newest = kpiWeeks[11]!
    const button = row(w, newest.week).get('button.toggle')
    expect(button.attributes('aria-expanded')).toBe('true')
    expect(button.text()).toContain('Operations by kind')
    const open = detail(w, newest.week)
    expect(shown(open)).toBe(true)
    expect(open.get('ul').attributes('aria-label')).toBe('Operations by kind, week of Nov 23, 2026')
    expect(open.findAll('.kind-name').map((k) => k.text())).toEqual([
      'Publish',
      'Open',
      'Search',
      'Visibility',
      'Restore',
      'Delete',
    ])
    expect(open.findAll('li').every((li) => li.findAll('dt').map((dt) => dt.text()).join() === 'Screen,CLI,MCP')).toBe(
      true,
    )
    for (const k of kinds) {
      for (const e of entries) {
        expect(open.get(`dd.${k}-${e}`).text()).toBe(String(newest.counts[k][e]))
      }
    }
    // Every other week starts closed.
    const others = w.findAll('tr.detail').filter((d) => d.attributes('id') !== open.attributes('id'))
    expect(others.length).toBeGreaterThan(0)
    expect(others.every((d) => !shown(d))).toBe(true)
    expect(w.findAll('button.toggle[aria-expanded="true"]')).toHaveLength(1)
  })

  it('opens the newest week that has operations when the current week has none', () => {
    const now = kpiWeeks[11]!
    const quietNow = [...kpiWeeks.slice(0, 11), { ...emptyKpiWeeks[11]!, week: now.week, start: now.start }]
    const w = show(quietNow)
    expect(row(w, now.week).find('button').exists()).toBe(false)
    const before = kpiWeeks[10]!
    expect(before.operations).toBeGreaterThan(0)
    expect(row(w, before.week).get('button.toggle').attributes('aria-expanded')).toBe('true')
    expect(shown(detail(w, before.week))).toBe(true)
    expect(w.findAll('button.toggle[aria-expanded="true"]')).toHaveLength(1)
  })

  it('opens and closes a week when its button is pressed', async () => {
    const w = show(kpiWeeks)
    const older = kpiWeeks[9]!
    const button = row(w, older.week).get('button.toggle')
    expect(button.attributes('aria-expanded')).toBe('false')
    expect(shown(detail(w, older.week))).toBe(false)

    await button.trigger('click')
    expect(button.attributes('aria-expanded')).toBe('true')
    expect(row(w, older.week).classes()).toContain('open')
    expect(shown(detail(w, older.week))).toBe(true)
    expect(detail(w, older.week).get('dd.open-screen').text()).toBe(String(older.counts.open.screen))
    // The week opened first stays open.
    expect(shown(detail(w, kpiWeeks[11]!.week))).toBe(true)

    await button.trigger('click')
    expect(button.attributes('aria-expanded')).toBe('false')
    expect(shown(detail(w, older.week))).toBe(false)
  })

  it('writes a week with no operations as a dash, not 0%, with nothing to open', () => {
    const w = show(kpiWeeks)
    const quiet = row(w, kpiWeeks[5]!.week)
    expect(quiet.get('td.share').text()).toBe('—')
    expect(quiet.get('td.operations').text()).toBe('0')
    expect(quiet.find('button').exists()).toBe(false)
    expect(quiet.find('.quiet .start').exists()).toBe(true)
    expect(w.findAll('tr.detail')).toHaveLength(kpiWeeks.filter((k) => k.operations > 0).length)
    // Only the oldest week, the last row, drops its bottom border.
    expect(w.findAll('tr.week-row.last').map((r) => r.get('.key').text())).toEqual([kpiWeeks[0]!.week])
  })

  it('dims the zero counts of an opened week', () => {
    const w = show(kpiWeeks)
    const newest = kpiWeeks[11]!
    const zeros = kinds.flatMap((k) => entries.filter((e) => newest.counts[k][e] === 0).map((e) => `${k}-${e}`))
    expect(zeros.length).toBeGreaterThan(0)
    const dimmed = detail(w, newest.week)
      .findAll('dd.zero')
      .map((d) => d.classes().find((c) => c.includes('-')))
    expect(dimmed.sort()).toEqual(zeros.sort())
  })

  it('groups the digits of large numbers', () => {
    const w = show(busyKpiWeeks)
    expect(w.get('td.opened').text()).toBe('14,936')
    expect(w.get('td.operations').text()).toBe('25,222')
    expect(w.get('dd.open-screen').text()).toBe('10,422')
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
    // Deleting a deck is counted too (#78), so the hint names it.
    expect(w.get('.empty-hint').text()).toContain('restore and delete')
  })

  it('speaks Japanese', () => {
    document.documentElement.lang = 'ja'
    const w = show(kpiWeeks)
    expect(w.get('thead tr').findAll('th').map((th) => th.text())).toEqual([
      '週',
      '置かれた資料',
      '開かれた回数',
      'AI クライアントの割合',
      '操作の合計',
    ])
    expect(rows(w)[0]![0]).toBe('2026/11/23')
    expect(w.get('.this-week').text()).toBe('今週')
    const open = detail(w, kpiWeeks[11]!.week)
    expect(open.get('ul').attributes('aria-label')).toBe('2026/11/23 の週の、種類ごとの操作')
    expect(open.findAll('.kind-name').map((k) => k.text())).toEqual(['置く', '開く', '検索', '見せる範囲', '版を戻す', '削除'])
    expect(open.get('li').findAll('dt').map((dt) => dt.text())).toEqual(['画面', 'CLI', 'MCP'])
    expect(show(emptyKpiWeeks).get('.empty-title').text()).toBe('まだ何も数えていません。')
    expect(show(emptyKpiWeeks).get('.empty-hint').text()).toContain('版を戻す、消すたびに')
  })
})
