package decks

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxTags caps the tags read from a deck.
	maxTags = 20
	// maxTagLen caps a tag, in characters; a longer tag is cut.
	maxTagLen = 64
	// maxQueryTerms caps the terms of a search; the rest are dropped.
	maxQueryTerms = 8
	// maxQueryLen caps the characters of all the terms of a search together.
	maxQueryLen = 200
	// snippetBefore and snippetAfter are the characters a snippet shows
	// before the start of the match and from it on; a run of whitespace
	// counts as one.
	snippetBefore = 40
	snippetAfter  = 100
)

// splitSlides returns the lines of slidesMD, as valid UTF-8 without a BOM
// or \r line ends, split as Title does: head holds the headmatter lines
// between a first `---` line and the next `---` line (nil without one) and
// body the lines after it (all of them without a headmatter).
func splitSlides(slidesMD []byte) (head, body []string) {
	s := validText(string(slidesMD))
	s = strings.TrimPrefix(s, "\uFEFF")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	if len(lines) > 0 && isDelimiter(lines[0]) {
		for i := 1; i < len(lines); i++ {
			if isDelimiter(lines[i]) {
				return lines[1:i], lines[i+1:]
			}
		}
	}
	return nil, lines
}

// Tags returns the deck's tags: the top-level `tags:` of its headmatter,
// either a flow list (`tags: [sales, 'demo', "導入"]`) or a block list
// (`tags:` and then `- item` lines). Any other value, a scalar, a map or a
// block scalar, gives no tags; so do items that are not one-line scalars.
//
// Each tag is trimmed and has its ASCII letters folded to lower case, and
// nothing more: `Sales` is `sales`, `導入` stays as it is. Empty tags are
// dropped and repeated ones kept once, in the order they come. A tag is cut
// to 64 characters and a deck has at most 20 tags. The slice is never nil.
func Tags(slidesMD []byte) []string {
	head, _ := splitSlides(slidesMD)
	tags := []string{}
	for i, l := range head {
		v, ok := strings.CutPrefix(l, "tags:")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		var items []string
		switch {
		case v == "" || v[0] == '#':
			items = blockList(head[i+1:])
		case v[0] == '[':
			items = flowList(strings.Join(append([]string{v[1:]}, head[i+1:]...), "\n"))
		}
		for _, item := range items {
			t := normalizeTag(item)
			if t == "" || contains(tags, t) {
				continue
			}
			tags = append(tags, t)
			if len(tags) == maxTags {
				break
			}
		}
		break
	}
	return tags
}

// normalizeTag trims s, folds its ASCII letters to lower case and cuts it
// to 64 characters, as Tags does to each tag, and makes it validText.
func normalizeTag(s string) string {
	return strings.TrimSpace(cutRunes(FoldASCII(strings.TrimSpace(validText(s))), maxTagLen))
}

// validText returns s as valid UTF-8 without NUL: invalid bytes and NUL,
// which PostgreSQL's text cannot hold, become U+FFFD. The text of a deck
// that is stored or searched for goes through it, so every store gets the
// same text and gives the same answer.
func validText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

// blockList reads the `- item` lines that follow a `tags:` line, skipping
// blank and comment lines, up to the first other line.
func blockList(lines []string) []string {
	var items []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || t[0] == '#' {
			continue
		}
		rest, ok := strings.CutPrefix(t, "-")
		if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
			break
		}
		v := strings.TrimSpace(rest)
		if v != "" && v[0] == '#' {
			continue // an empty item and a comment
		}
		if v != "" && v[0] != '"' && v[0] != '\'' && plainCollection(v) {
			continue
		}
		items = append(items, yamlScalar(v))
	}
	return items
}

// flowList reads the items of a flow list from s, the text after its `[`.
// A list that is not closed or holds a nested list or map gives nil.
func flowList(s string) []string {
	items := []string{}
	i := 0
	skip := func() {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n') {
			i++
		}
	}
	for {
		skip()
		if i >= len(s) {
			return nil
		}
		if s[i] == ']' {
			return items
		}
		if s[i] == '#' { // a comment, up to the end of its line
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				return nil
			}
			i += j
			continue
		}
		switch s[i] {
		case '"', '\'':
			j := closingQuote(s, i)
			if j < 0 {
				return nil
			}
			items = append(items, yamlScalar(s[i:j+1]))
			i = j + 1
			skip()
		default:
			j := strings.IndexAny(s[i:], ",]")
			if j < 0 {
				return nil
			}
			v := strings.TrimSpace(strings.ReplaceAll(s[i:i+j], "\n", " "))
			if strings.ContainsAny(v, "[]{}") {
				return nil
			}
			if !plainCollection(v) {
				items = append(items, yamlScalar(v))
			}
			i += j
		}
		if i >= len(s) {
			return nil
		}
		switch s[i] {
		case ',':
			i++
		case ']':
			return items
		default:
			return nil // text after a quoted item
		}
	}
}

// closingQuote returns the index of the quote that closes the quoted
// scalar starting at s[start], or -1.
func closingQuote(s string, start int) int {
	q := s[start]
	for i := start + 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++
		case s[i] == q:
			return i
		}
	}
	return -1
}

// plainCollection reports whether the plain value v is a nested list or
// map rather than a scalar.
func plainCollection(v string) bool {
	return v != "" && (v[0] == '[' || v[0] == '{' || v == "-" || strings.HasPrefix(v, "- ") ||
		strings.Contains(v, ": ") || strings.HasSuffix(v, ":"))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// cutRunes cuts s to at most n characters.
func cutRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// IndexBody returns the text of slidesMD to search: validText without the
// BOM, the \r line ends and the headmatter block. The dist is never read.
func IndexBody(slidesMD []byte) string {
	_, body := splitSlides(slidesMD)
	return strings.Join(body, "\n")
}

// ParseQuery splits a search into its terms on whitespace, the ASCII space
// and U+3000 among it. Words are not broken further: `導入` is one term.
// Terms that differ only in ASCII case are kept once, as first written.
// At most 8 terms are kept, and the terms have at most 200 characters
// together; the term that crosses that is cut. The slice is never nil.
func ParseQuery(q string) []string {
	terms := []string{}
	var folded []string
	left := maxQueryLen
	for _, t := range strings.FieldsFunc(validText(q), unicode.IsSpace) {
		if len(terms) == maxQueryTerms || left == 0 {
			break
		}
		f := FoldASCII(t)
		if contains(folded, f) {
			continue
		}
		t = cutRunes(t, left)
		left -= utf8.RuneCountInString(t)
		terms = append(terms, t)
		folded = append(folded, f)
	}
	return terms
}

// FoldASCII turns the ASCII letters of s to lower case and leaves every
// other character, and the length of s, as it is.
func FoldASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if 'A' <= s[i] && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if 'A' <= b[j] && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// Snippet returns the text around the first place in body where one of
// terms occurs, ASCII case ignored: about 40 characters before it and 100
// from it on (all of the match at least), with runs of whitespace as one
// space and … where the text goes on. It reads body as plainText, without
// the Markdown and HTML markup, so it gives "" when no term occurs there.
func Snippet(body string, terms []string) string {
	body = plainText(strings.ToValidUTF8(body, "\uFFFD"))
	fb := FoldASCII(body)
	start, end := -1, -1
	for _, t := range terms {
		if t == "" {
			continue
		}
		i := strings.Index(fb, FoldASCII(t))
		if i < 0 {
			continue
		}
		if start < 0 || i < start || (i == start && i+len(t) > end) {
			start, end = i, i+len(t)
		}
	}
	if start < 0 {
		return ""
	}

	from := start
	for n := 0; from > 0 && n < snippetBefore; n++ {
		from = stepBack(body, from)
	}
	to := start
	for n := 0; to < len(body) && n < snippetAfter; n++ {
		to = stepForward(body, to)
	}
	to = max(to, end)

	s := collapse(body[from:to])
	if strings.TrimFunc(body[:from], isBlank) != "" {
		s = "…" + s
	}
	if strings.TrimFunc(body[to:], isBlank) != "" {
		s += "…"
	}
	return s
}

func isBlank(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// stepBack returns the start of the character, or the run of blanks, that
// ends at body[i].
func stepBack(body string, i int) int {
	r, n := utf8.DecodeLastRuneInString(body[:i])
	i -= n
	if isBlank(r) {
		for i > 0 {
			r, n := utf8.DecodeLastRuneInString(body[:i])
			if !isBlank(r) {
				break
			}
			i -= n
		}
	}
	return i
}

// stepForward returns the end of the character, or the run of blanks, that
// starts at body[i].
func stepForward(body string, i int) int {
	r, n := utf8.DecodeRuneInString(body[i:])
	i += n
	if isBlank(r) {
		for i < len(body) {
			r, n := utf8.DecodeRuneInString(body[i:])
			if !isBlank(r) {
				break
			}
			i += n
		}
	}
	return i
}

// collapse turns runs of whitespace and control characters into one space
// and trims the ends.
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if isBlank(r) {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
