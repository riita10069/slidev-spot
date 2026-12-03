import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { sampleVersions } from '../../test/fake-deck-api'
import VersionHistory from './VersionHistory.vue'

const deckId = '3f9c2a1b7d4e5a60'

function show(props: { versions?: typeof sampleVersions; current?: number } = {}) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div />' } }] })
  return mount(VersionHistory, {
    props: { deckId, versions: props.versions ?? sampleVersions, current: props.current ?? 3 },
    global: { plugins: [router] },
  })
}

describe('VersionHistory', () => {
  beforeEach(() => {
    document.documentElement.lang = 'en'
  })
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it('lists the versions newest first, each a link to its page', () => {
    const w = show()
    expect(w.get('h2').text()).toBe('Versions')
    const rows = w.findAll('a.row')
    expect(rows.map((r) => r.get('.number').text())).toEqual(['Version 3', 'Version 2', 'Version 1'])
    expect(rows.map((r) => r.attributes('href'))).toEqual([
      `/decks/${deckId}/versions/3`,
      `/decks/${deckId}/versions/2`,
      `/decks/${deckId}/versions/1`,
    ])
    expect(rows[0]!.get('time').attributes('datetime')).toBe('2026-11-30T12:00:00Z')
    expect(rows[0]!.get('.by').text()).toBe('by aiko')
  })

  it('marks the latest, the one showing, and what a rollback brought back', () => {
    const w = show({ current: 2 })
    const rows = w.findAll('a.row')
    expect(rows.map((r) => r.find('.latest').exists())).toEqual([true, false, false])
    expect(rows[0]!.get('.latest').text()).toBe('Latest')
    expect(rows.map((r) => r.attributes('aria-current'))).toEqual([undefined, 'page', undefined])
    expect(rows[0]!.get('.restored').text()).toBe('Restored from version 1')
    expect(rows[1]!.find('.restored').exists()).toBe(false)
  })

  it('names no publisher when the API leaves them out', () => {
    const w = show({ versions: sampleVersions.map(({ publishedBy: _, ...v }) => v) })
    expect(w.find('.by').exists()).toBe(false)
    expect(w.findAll('time')).toHaveLength(3)
  })

  it('speaks Japanese', () => {
    document.documentElement.lang = 'ja'
    const w = show()
    expect(w.get('h2').text()).toBe('版')
    const first = w.get('a.row')
    expect(first.get('.number').text()).toBe('版 3')
    expect(first.get('.latest').text()).toBe('最新')
    expect(first.get('.by').text()).toBe('置いた人: aiko')
    expect(first.get('.restored').text()).toBe('版 1 を戻したもの')
  })
})
