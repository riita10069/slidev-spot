import { en, type MessageKey, type Messages } from './en'
import { ja } from './ja'

export type Locale = 'en' | 'ja'

export const messages: Record<Locale, Messages> = { en, ja }

// <html lang> carries the language (index.html ships "en"): 'ja' (or ja-*)
// gives Japanese and anything else English.
export function currentLocale(): Locale {
  const lang = document.documentElement.lang.toLowerCase()
  return lang === 'ja' || lang.startsWith('ja-') ? 'ja' : 'en'
}

export function useI18n() {
  const locale = currentLocale()
  const t = (key: MessageKey): string => messages[locale][key]
  return { locale, t }
}
