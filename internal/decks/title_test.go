package decks

import (
	"strings"
	"testing"
)

func TestTitle(t *testing.T) {
	long := strings.Repeat("長", 250)
	for _, tt := range []struct {
		name, md, want string
	}{
		{"headmatter", "---\ntheme: default\ntitle: Quarterly review\n---\n\n# Agenda\n", "Quarterly review"},
		{"japanese headmatter", "---\ntitle: 新製品のご提案\n---\n# 目次\n", "新製品のご提案"},
		{"double quotes", "---\ntitle: \"Say \\\"hi\\\" # not a comment\"\n---\n", `Say "hi" # not a comment`},
		{"single quotes", "---\ntitle: 'It''s here' # comment\n---\n", "It's here"},
		{"plain with comment", "---\ntitle: Roadmap # draft\n---\n", "Roadmap"},
		{"bom and crlf", "\uFEFF---\r\ntitle: Windows deck\r\n---\r\n# Heading\r\n", "Windows deck"},
		{"empty title falls to heading", "---\ntitle:\n---\n# 営業 ##\n", "営業"},
		{"quoted empty title", "---\ntitle: ''\n---\n# Heading\n", "Heading"},
		{"block scalar skipped", "---\ntitle: |\n  Multi\n  line\n---\n# From heading\n", "From heading"},
		{"folded scalar skipped", "---\ntitle: >-\n  Folded\n---\n# Folded heading\n", "Folded heading"},
		{"nested title ignored", "---\ninfo:\n  title: Nested\n---\n# Top\n", "Top"},
		{"title key in body ignored", "# Real\n\ntitle: not this\n", "Real"},
		{"no headmatter", "# Hello world\n\nSome text\n", "Hello world"},
		{"heading after fence", "```md\n# In code\n```\n\n~~~\n# also code\n~~~\n# Outside\n", "Outside"},
		{"longer closing fence", "````\n```\n# still code\n````\n# After\n", "After"},
		{"level two is not a title", "## Section\n# Main\n", "Main"},
		{"no space is not a heading", "#hashtag\n# Proper\n", "Proper"},
		{"closing hashes", "# Title ###\n", "Title"},
		{"hash in text kept", "# C#\n", "C#"},
		{"indented heading", "   # Indented\n", "Indented"},
		{"indented code", "    # code\n# Real\n", "Real"},
		{"heading in later slide", "---\nlayout: cover\n---\n\nIntro\n\n---\n\n# 二枚目\n", "二枚目"},
		{"unclosed headmatter", "---\ntitle: Never closed\n# Heading\n", "Heading"},
		{"whitespace collapsed", "# A \t  B\n", "A B"},
		{"nothing", "Just text\n", "deck-name"},
		{"empty", "", "deck-name"},
		{"only an empty heading", "#\n# \n", "deck-name"},
		{"nul", "# A\x00B\n", "A\uFFFDB"},
		{"long title cut", "# " + long + "\n", strings.Repeat("長", 200)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Title([]byte(tt.md), "deck-name"); got != tt.want {
				t.Errorf("Title() = %q, want %q", got, tt.want)
			}
		})
	}
}
