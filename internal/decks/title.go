package decks

import (
	"strings"
	"unicode"
)

// maxTitleLen caps a title, in characters.
const maxTitleLen = 200

// Title returns the deck's title from its slides.md, the first of:
//  1. the top-level `title:` of the headmatter, the block between a first
//     `---` line and the next `---` line, without its quotes; an empty
//     value or a block scalar (| or >) is skipped;
//  2. the text of the first `# ` heading outside fenced code;
//  3. name.
//
// It reads just enough YAML for the title and is cut to 200 characters.
func Title(slidesMD []byte, name string) string {
	s := strings.ToValidUTF8(string(slidesMD), "\uFFFD")
	s = strings.TrimPrefix(s, "\uFEFF")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}

	body := lines
	if len(lines) > 0 && isDelimiter(lines[0]) {
		for i := 1; i < len(lines); i++ {
			if isDelimiter(lines[i]) {
				if t := clean(headmatterTitle(lines[1:i])); t != "" {
					return t
				}
				body = lines[i+1:]
				break
			}
		}
	}
	if t := clean(firstHeading(body)); t != "" {
		return t
	}
	return name
}

func isDelimiter(line string) bool {
	return strings.TrimRight(line, " \t") == "---"
}

// headmatterTitle returns the value of the top-level `title:` key, or "".
func headmatterTitle(lines []string) string {
	for _, l := range lines {
		v, ok := strings.CutPrefix(l, "title:")
		if !ok {
			continue
		}
		return yamlScalar(strings.TrimSpace(v))
	}
	return ""
}

// yamlScalar reads a one-line YAML scalar: a double-quoted string with its
// common escapes, a single-quoted string with ” for a quote, or a plain
// value up to a " #" comment. Block scalars and anything it cannot read
// give "".
func yamlScalar(v string) string {
	switch {
	case v == "":
		return ""
	case v[0] == '|' || v[0] == '>':
		return ""
	case v[0] == '"':
		var b strings.Builder
		for i := 1; i < len(v); i++ {
			c := v[i]
			switch {
			case c == '"':
				return b.String()
			case c == '\\' && i+1 < len(v):
				i++
				switch v[i] {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				default: // \" \\ \/ and the rest: the character itself
					b.WriteByte(v[i])
				}
			default:
				b.WriteByte(c)
			}
		}
		return "" // no closing quote
	case v[0] == '\'':
		var b strings.Builder
		for i := 1; i < len(v); i++ {
			if v[i] != '\'' {
				b.WriteByte(v[i])
				continue
			}
			if i+1 < len(v) && v[i+1] == '\'' {
				b.WriteByte('\'')
				i++
				continue
			}
			return b.String()
		}
		return "" // no closing quote
	default:
		if i := strings.Index(v, " #"); i >= 0 {
			v = v[:i]
		}
		return strings.TrimSpace(v)
	}
}

// firstHeading returns the text of the first ATX level-1 heading outside
// fenced code, without a closing run of #'s, or "".
func firstHeading(lines []string) string {
	var fence string // the opening fence while inside fenced code
	for _, l := range lines {
		t, indent := trimIndent(l)
		if indent > 3 {
			continue // indented code
		}
		if fence != "" {
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]+" \t") == "" {
				fence = ""
			}
			continue
		}
		if f := openingFence(t); f != "" {
			fence = f
			continue
		}
		if t == "#" {
			continue // an empty heading
		}
		rest, ok := strings.CutPrefix(t, "# ")
		if !ok {
			rest, ok = strings.CutPrefix(t, "#\t")
		}
		if !ok {
			continue
		}
		if h := headingText(rest); h != "" {
			return h
		}
	}
	return ""
}

func trimIndent(l string) (string, int) {
	n := 0
	for n < len(l) && l[n] == ' ' {
		n++
	}
	return l[n:], n
}

// openingFence returns the run of 3 or more ` or ~ that opens fenced code
// on t, or "".
func openingFence(t string) string {
	if t == "" || (t[0] != '`' && t[0] != '~') {
		return ""
	}
	n := 0
	for n < len(t) && t[n] == t[0] {
		n++
	}
	if n < 3 || (t[0] == '`' && strings.Contains(t[n:], "`")) {
		return ""
	}
	return t[:n]
}

// headingText trims the heading and its optional closing sequence: a run of
// #'s that is the whole text or follows a space.
func headingText(s string) string {
	s = strings.TrimSpace(s)
	trimmed := strings.TrimRight(s, "#")
	if trimmed == "" || strings.HasSuffix(trimmed, " ") || strings.HasSuffix(trimmed, "\t") {
		s = trimmed
	}
	return strings.TrimSpace(s)
}

// clean turns runs of whitespace and control characters into one space and
// cuts the result to maxTitleLen characters.
func clean(s string) string {
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			space = b.Len() > 0
			continue
		}
		if n == maxTitleLen {
			break
		}
		if space {
			if n+1 == maxTitleLen {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
