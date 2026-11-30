package appserver

import (
	"math"
	"strconv"
	"strings"
)

// supported lists the UI languages; the first one is the fallback.
var supported = []string{"en", "ja"}

// pickLang chooses the UI language from an Accept-Language header value
// (RFC 9110 §12.5.4). A region subtag counts for its language (ja-JP is ja),
// '*' covers every supported language not named, the highest q wins, and a
// tie goes to the language listed first. Entries that do not parse are
// skipped; when nothing supported is acceptable the answer is "en".
func pickLang(header string) string {
	type pref struct {
		q   float64
		pos int
		set bool
	}
	named := map[string]*pref{}
	var star pref
	for pos, item := range strings.Split(header, ",") {
		tag, q, ok := parseItem(item)
		if !ok {
			continue
		}
		p := &star
		if tag != "*" {
			primary, _, _ := strings.Cut(tag, "-")
			if named[primary] == nil {
				named[primary] = &pref{}
			}
			p = named[primary]
		}
		if !p.set {
			*p = pref{q: q, pos: pos, set: true}
		} else if q > p.q {
			p.q = q
		}
	}
	best, bestQ, bestPos := supported[0], 0.0, 0
	for _, lang := range supported {
		p := named[lang]
		if p == nil {
			p = &star
		}
		if !p.set || p.q <= 0 {
			continue
		}
		if p.q > bestQ || (p.q == bestQ && p.pos < bestPos) {
			best, bestQ, bestPos = lang, p.q, p.pos
		}
	}
	return best
}

// parseItem parses one element, a tag optionally followed by a ";q" weight
// such as 0.8, into a lower-cased tag and its weight, which is 1 when absent.
func parseItem(item string) (tag string, q float64, ok bool) {
	tag, params, _ := strings.Cut(item, ";")
	tag = strings.ToLower(strings.TrimSpace(tag))
	if !validTag(tag) {
		return "", 0, false
	}
	q = 1
	for _, param := range strings.Split(params, ";") {
		k, v, found := strings.Cut(strings.TrimSpace(param), "=")
		if !found || !strings.EqualFold(strings.TrimSpace(k), "q") {
			continue
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || math.IsNaN(f) || f < 0 || f > 1 {
			return "", 0, false
		}
		q = f
	}
	return tag, q, true
}

// validTag accepts '*' and language ranges of 1-8 letter or digit subtags
// joined by '-', with a letters-only first subtag.
func validTag(tag string) bool {
	if tag == "*" {
		return true
	}
	for i, sub := range strings.Split(tag, "-") {
		if len(sub) < 1 || len(sub) > 8 {
			return false
		}
		for _, c := range sub {
			letter := c >= 'a' && c <= 'z'
			if !letter && (i == 0 || c < '0' || c > '9') {
				return false
			}
		}
	}
	return true
}
