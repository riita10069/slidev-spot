// Looking for what must not show: the secrets of a deck a caller may not see
// (its title, words, tag, name, id) in a response or a page text, after the
// values the caller itself supplied in the request (the id in the path, the
// word in q=) are masked, since an address or a heading may echo them back.

const placeholder = '<supplied>'

// text with every occurrence of each value, as it is or percent-encoded,
// replaced by one placeholder, in any case (a page may change the case of a
// text with CSS). Two answers to the same request with different supplied
// values compare equal once each is masked with its own.
export function masked(text: string, ...values: string[]): string {
  let out = text
  for (const v of values) {
    if (v === '') continue
    for (const form of new Set([v, encodeURIComponent(v)])) {
      out = out.replace(new RegExp(form.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi'), placeholder)
    }
  }
  return out
}

// The secrets that show in text, in any case, once the supplied values are
// masked.
export function leaks(text: string, secrets: string[], supplied: string[] = []): string[] {
  const seen = masked(text, ...supplied).toLowerCase()
  return secrets.filter((s) => s !== '' && seen.includes(s.toLowerCase()))
}
