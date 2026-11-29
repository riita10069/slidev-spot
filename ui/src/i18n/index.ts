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

// placeholders lists the {name} slots in a message, which both languages
// must have alike.
export function placeholders(message: string): string[] {
  return [...message.matchAll(/\{(\w+)\}/g)].map((m) => m[1]!).sort()
}

export function useI18n() {
  const locale = currentLocale()
  // t fills {name} slots from vars; a slot without a value stays as it is.
  const t = (key: MessageKey, vars: Record<string, string | number> = {}): string =>
    messages[locale][key].replace(/\{(\w+)\}/g, (slot, name: string) =>
      name in vars ? String(vars[name]) : slot,
    )
  return { locale, t }
}
