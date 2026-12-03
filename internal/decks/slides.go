package decks

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Page is one page of a deck as Slidev shows it: its number, from 1, and
// the Markdown of its slide without the slide's frontmatter, trimmed, with
// its speaker-note comments kept.
type Page struct {
	Number   int
	Markdown string
}

var (
	// slideFrontmatter and slideYAMLBlock are matter() of @slidev/parser:
	// a slide that starts with a `---` line has the text up to the next
	// `---` as its frontmatter; otherwise a ```yaml block at its start is.
	slideFrontmatter = regexp.MustCompile("\\A---.*\n((?s:.*?))---")
	slideYAMLBlock   = regexp.MustCompile("\\A\\s*```ya?ml((?s:.*?))```")
	// tildeFence opens a ~~~ code block.
	tildeFence = regexp.MustCompile(`^ {0,3}~~~`)
	// slideKey is a top-level `hide:`, `disabled:` or `src:` line of a
	// frontmatter, the key plain or quoted with spaces allowed before the
	// colon, and its value.
	slideKey = regexp.MustCompile(`^(hide|disabled|src|"(?:hide|disabled|src)"|'(?:hide|disabled|src)')[ \t]*:(?:[ \t](.*))?$`)
	// yamlFalsyNumber is a YAML 1.2 core number that JavaScript reads as
	// false: a zero or NaN.
	yamlFalsyNumber = regexp.MustCompile(`^(?:[-+]?(?:0+(?:\.0*)?|\.0+)(?:[eE][-+]?[0-9]+)?|0o0+|0x0+|\.(?:nan|NaN|NAN))$`)
)

// Pages splits a slides.md into the pages Slidev shows. It follows the
// splitting of @slidev/parser (parseSync, parseSlide and matter in
// packages/parser/src/core.ts, and loadSlide in fs.ts, as of v53.2):
//
//   - a BOM is dropped and CRLF read as LF;
//   - a line that starts with `---` (trailing spaces ignored) ends a slide,
//     unless it is inside fenced code (``` or ~~~, closed by the next line
//     that starts with the same indent and fence) or an HTML comment;
//   - when the line after such a `---` is not blank (and the line is not
//     `----`), the lines up to the next `---` line are the slide's
//     frontmatter; for the first `---` of the file it is the headmatter,
//     slide 1's frontmatter. Slidev reads the block as frontmatter even
//     when it is not YAML, so its text is never part of the page;
//   - otherwise a ```yaml (or ```yml) block at the very start of a slide is
//     its frontmatter;
//   - a slide with a true `hide:` or `disabled:` gets no page, and the
//     numbering skips it, as Slidev's routes do.
//
// A slide with `src:` imports the slides of another file, which a deck
// does not carry, so it counts as one page with empty text. Slidev gives it
// as many pages as the imported file (or its `#range`) has visible slides,
// and none when that file is missing, outside the project, imported in a
// circle or has no visible slide, so the numbers after a `src:` slide may
// differ from Slidev's.
//
// The frontmatter is not parsed as YAML: only its top-level `hide:`,
// `disabled:` and `src:` lines (the key plain or quoted, spaces allowed
// before the colon) are read, as a one-line value with JavaScript's
// truthiness; a block scalar (| or >) is true when an indented line
// follows it. A value on the lines after the key, and keys a broken YAML
// block would swallow, are not seen.
// An empty file is one empty page, as in Slidev.
func Pages(md []byte) []Page {
	pages := []Page{}
	for _, raw := range slideTexts(md) {
		body, meta := slideMatter(raw)
		switch {
		case truthy(meta["hide"]) || truthy(meta["disabled"]):
			continue
		case truthy(meta["src"]):
			body = ""
		}
		pages = append(pages, Page{Number: len(pages) + 1, Markdown: strings.TrimSpace(body)})
	}
	return pages
}

// slideTexts returns the raw text of each slide, frontmatter included,
// the way parseSync of @slidev/parser cuts the file.
func slideTexts(md []byte) []string {
	s := strings.ToValidUTF8(string(md), "\uFFFD")
	s = strings.TrimPrefix(s, "\uFEFF")
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")

	var slides []string
	start := 0
	slice := func(end int) {
		if start == end {
			return
		}
		slides = append(slides, strings.Join(lines[start:end], "\n"))
		start = end + 1
	}
	inComment := false
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		line := strings.TrimRightFunc(raw, unicode.IsSpace)
		if inComment {
			inComment = htmlCommentOpen(raw, true)
			continue
		}
		trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
		switch {
		case strings.HasPrefix(line, "---"):
			slice(i)
			if (len(line) == 3 || line[3] != '-') && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
				start = i
				for i++; i < len(lines); i++ {
					if strings.TrimRightFunc(lines[i], unicode.IsSpace) == "---" {
						break
					}
				}
			}
		case strings.HasPrefix(trimmed, "```") || tildeFence.MatchString(line):
			// The fence with its indent; the block ends at the next line
			// that starts with it, and an unclosed one is no block.
			indent := line[:len(line)-len(trimmed)]
			level := indent + trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
			for j := i + 1; j < len(lines); j++ {
				if strings.HasPrefix(lines[j], level) {
					i = j
					break
				}
			}
		default:
			inComment = htmlCommentOpen(raw, false)
		}
	}
	if start <= len(lines)-1 {
		slice(len(lines))
	}
	return slides
}

// htmlCommentOpen reports whether an HTML comment is still open at the end
// of line, given whether one was open at its start.
func htmlCommentOpen(line string, open bool) bool {
	for line != "" {
		if open {
			end := strings.Index(line, "-->")
			if end < 0 {
				return true
			}
			open, line = false, line[end+3:]
			continue
		}
		start := strings.Index(line, "<!--")
		if start < 0 {
			return false
		}
		end := strings.Index(line[start+4:], "-->")
		if end < 0 {
			return true
		}
		line = line[start+4+end+3:]
	}
	return open
}

// slideMatter splits a slide into its body and the top-level `hide:`,
// `disabled:` and `src:` values of its frontmatter, unparsed.
func slideMatter(raw string) (body string, meta map[string]string) {
	m := slideFrontmatter.FindStringSubmatch(raw)
	if m == nil {
		m = slideYAMLBlock.FindStringSubmatch(raw)
	} else if strings.HasPrefix(strings.TrimLeftFunc(m[1], unicode.IsSpace), "<!--") {
		// Slidev drops a frontmatter that starts with a comment, the
		// slide text after a `---` without a blank line, and the text with it.
		return raw[len(m[0]):], nil
	}
	if m == nil {
		return raw, nil
	}
	meta = map[string]string{}
	lines := strings.Split(m[1], "\n")
	for i, l := range lines {
		k := slideKey.FindStringSubmatch(l)
		if k == nil {
			continue
		}
		key := strings.Trim(k[1], `"'`)
		if _, seen := meta[key]; seen {
			continue
		}
		v := strings.TrimSpace(k[2])
		if v != "" && (v[0] == '|' || v[0] == '>') {
			// A block scalar is the indented lines after the key; read
			// it as "" or as a string that is not empty.
			v = `""`
			for _, next := range lines[i+1:] {
				if strings.TrimSpace(next) == "" {
					continue
				}
				if next[0] == ' ' || next[0] == '\t' {
					v = `"x"`
				}
				break
			}
		}
		meta[key] = v
	}
	return raw[len(m[0]):], meta
}

// truthy reports whether a one-line YAML value is true in JavaScript: not
// empty, null, false, zero or NaN. A quoted value is a string, true when it
// is not empty.
func truthy(v string) bool {
	switch {
	case v == "":
		return false
	case v[0] == '"' || v[0] == '\'':
		return yamlScalar(v) != ""
	}
	switch v = yamlScalar(v); v {
	case "", "~", "null", "Null", "NULL", "false", "False", "FALSE":
		return false
	}
	return !yamlFalsyNumber.MatchString(v)
}

// Pages returns the deck with the id and the pages of its slides.md (see
// Pages) when the viewer may see the deck, and ErrNotFound both when there
// is no such deck and when the viewer may not see it. It reads the stored
// slides.md only, never the built SPA.
func (s *Service) Pages(ctx context.Context, viewer Viewer, id string) (Deck, []Page, error) {
	d, err := s.Get(ctx, viewer, id)
	if err != nil {
		return Deck{}, nil, err
	}
	md, err := os.ReadFile(filepath.Join(s.storage.ContentDir(d.ID, d.ContentID), "slides.md"))
	if errors.Is(err, fs.ErrNotExist) {
		// A publish of the deck may have replaced these files meanwhile;
		// read the deck's new ones.
		var again Deck
		if again, err = s.Get(ctx, viewer, id); err != nil {
			return Deck{}, nil, err
		}
		d = again
		md, err = os.ReadFile(filepath.Join(s.storage.ContentDir(d.ID, d.ContentID), "slides.md"))
	}
	if err != nil {
		return Deck{}, nil, err
	}
	return d, Pages(md), nil
}
