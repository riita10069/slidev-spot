import { afterEach, describe, expect, it } from 'vitest'
import { currentLocale, messages, useI18n } from '.'

describe('messages', () => {
  it('has the same keys in English and Japanese', () => {
    expect(Object.keys(messages.ja).sort()).toEqual(Object.keys(messages.en).sort())
  })

  it.each(Object.entries(messages))('has no empty values in %s', (_, m) => {
    for (const [key, value] of Object.entries(m)) {
      expect(value.trim(), key).not.toBe('')
    }
  })
})

describe('useI18n', () => {
  afterEach(() => {
    document.documentElement.lang = ''
  })

  it.each([
    ['ja', 'ja'],
    ['ja-JP', 'ja'],
    ['en', 'en'],
    ['fr', 'en'],
    ['', 'en'],
  ])('picks %j as %s', (lang, want) => {
    document.documentElement.lang = lang
    expect(currentLocale()).toBe(want)
  })

  it('translates with the current locale', () => {
    document.documentElement.lang = 'ja'
    expect(useI18n().t('home.empty.title')).toBe('まだ資料がありません')
    document.documentElement.lang = 'en'
    expect(useI18n().t('home.empty.title')).toBe('No decks yet')
  })
})
