package decks

import (
	"regexp"
	"strings"
)

var (
	// slideMeta is a line of a slide's own headmatter, such as `layout: cover`.
	slideMeta = regexp.MustCompile(`^[A-Za-z][\w-]*:(\s|$)`)
	// slotMark is a Slidev slot line, such as `::right::`.
	slotMark = regexp.MustCompile(`^\s*::[\w-]+::\s*$`)
	// fence opens or closes a code block.
	fence = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	// blockMark is the marker a heading, quote or list item starts with.
	blockMark = regexp.MustCompile(`^\s*(#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)`)
	// image and link keep their text: ![alt](src) and [text](href).
	image = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	link  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	// htmlTag is an HTML or Vue tag; the text between tags stays.
	htmlTag = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)
	// emphasis is the inline markup that only styles the text around it.
	emphasis = strings.NewReplacer("<!--", " ", "-->", " ", "**", "", "__", "", "`", "")
)

// plainText returns the body of a slides.md (as IndexBody gives it) as the
// text a reader sees, for a snippet: slide separators, the slides' own
// headmatter, code fences, Slidev slot lines, HTML and Vue tags and the
// Markdown markers are left out, and the words of headings, lists, links,
// code and speaker notes stay. It works line by line, so a line keeps its
// place among the others.
func plainText(body string) string {
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines))
	// open is the fence of the code block the line is in, "" outside one;
	// only a fence of the same character, at least as long, closes it.
	open := ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if m := fence.FindStringSubmatch(line); m != nil {
			switch {
			case open == "":
				open = m[1]
				continue
			case m[1][0] == open[0] && len(m[1]) >= len(open) && strings.TrimSpace(line) == m[1]:
				open = ""
				continue
			}
		}
		if open != "" {
			out = append(out, line)
			continue
		}
		if strings.TrimSpace(line) == "---" {
			// A slide's own headmatter sits between this separator and the
			// next one and has only `key: value` lines.
			if end := slideMetaEnd(lines, i+1); end > 0 {
				i = end
			}
			continue
		}
		if slotMark.MatchString(line) {
			continue
		}
		line = blockMark.ReplaceAllString(line, "")
		line = image.ReplaceAllString(line, "$1")
		line = link.ReplaceAllString(line, "$1")
		line = htmlTag.ReplaceAllString(line, " ")
		out = append(out, emphasis.Replace(line))
	}
	return strings.Join(out, "\n")
}

// slideMetaEnd returns the index of the `---` line that closes a slide's
// headmatter starting at lines[from], or 0 when the lines from there are
// not one (an empty block, or a line that is not `key: value`).
func slideMetaEnd(lines []string, from int) int {
	seen := false
	for j := from; j < len(lines); j++ {
		s := strings.TrimSpace(lines[j])
		switch {
		case s == "---":
			if seen {
				return j
			}
			return 0
		case s == "":
		case slideMeta.MatchString(s):
			seen = true
		default:
			return 0
		}
	}
	return 0
}
