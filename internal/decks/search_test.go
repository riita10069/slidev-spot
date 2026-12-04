package decks

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTags(t *testing.T) {
	var many []string
	for i := range 25 {
		many = append(many, fmt.Sprintf("t%d", i))
	}
	var want20 []string
	for i := range 20 {
		want20 = append(want20, fmt.Sprintf("t%d", i))
	}
	long := strings.Repeat("長", 70)

	for _, tt := range []struct {
		name, md string
		want     []string
	}{
		{"flow list", "---\ntitle: Pitch\ntags: [sales, 'demo', \"導入\"]\n---\n# Pitch\n", []string{"sales", "demo", "導入"}},
		{"block list", "---\ntags:\n  - sales\n  - 'demo'\n  - \"導入\"\ntheme: default\n---\n", []string{"sales", "demo", "導入"}},
		{"block list not indented", "---\ntags:\n- sales\n- demo\n---\n", []string{"sales", "demo"}},
		{"block list with comments and blank lines", "---\ntags: # topics\n  # first\n  - sales # main\n\n  - demo\ntitle: x\n  - not a tag\n---\n", []string{"sales", "demo"}},
		{"quoting", "---\ntags: ['It''s', \"a, b\", \"say \\\"hi\\\"\", 'x]y']\n---\n", []string{"it's", "a, b", `say "hi"`, "x]y"}},
		{"ascii case folded", "---\ntags: [Sales, DEMO, MiXeD]\n---\n", []string{"sales", "demo", "mixed"}},
		{"only ascii folded", "---\ntags: [Ärger, ΣΑΣ, ＡＢＣ]\n---\n", []string{"Ärger", "ΣΑΣ", "ＡＢＣ"}},
		{"japanese unchanged", "---\ntags:\n  - 営業\n  - 導入事例\n---\n", []string{"営業", "導入事例"}},
		{"trimmed", "---\ntags: ['  sales  ', \"\tdemo \"]\n---\n", []string{"sales", "demo"}},
		{"empty dropped", "---\ntags: [a, '', \"  \", , b,]\n---\n", []string{"a", "b"}},
		{"duplicates kept once in order", "---\ntags: [b, a, B, 'a', c]\n---\n", []string{"b", "a", "c"}},
		{"flow list with comment", "---\ntags: [a, b] # topics\n---\n", []string{"a", "b"}},
		{"flow list over lines", "---\ntags: [a,\n  b,\n  c]\ntitle: x\n---\n", []string{"a", "b", "c"}},
		{"flow list with comments inside", "---\ntags: [ # topics\n  a, # first\n  b]\n---\n", []string{"a", "b"}},
		{"comment-only item", "---\ntags:\n  - # placeholder\n  - sales\n---\n", []string{"sales"}},
		{"empty flow list", "---\ntags: []\n---\n", []string{}},
		{"bom and crlf", "\uFEFF---\r\ntags: [Sales, demo]\r\n---\r\n", []string{"sales", "demo"}},
		{"crlf block list", "---\r\ntags:\r\n  - a\r\n  - b\r\n---\r\n", []string{"a", "b"}},
		{"no headmatter", "# Pitch\n\ntags: [sales]\n", []string{}},
		{"unclosed headmatter", "---\ntags: [sales]\n# Pitch\n", []string{}},
		{"scalar ignored", "---\ntags: sales\n---\n", []string{}},
		{"quoted scalar ignored", "---\ntags: 'sales'\n---\n", []string{}},
		{"map ignored", "---\ntags:\n  sales: yes\n---\n", []string{}},
		{"flow map ignored", "---\ntags: {sales: yes}\n---\n", []string{}},
		{"block scalar ignored", "---\ntags: |\n  - sales\n---\n", []string{}},
		{"unclosed flow list", "---\ntags: [sales, demo\ntitle: x\n---\n", []string{}},
		{"nested flow list", "---\ntags: [a, [b, c]]\n---\n", []string{}},
		{"unclosed quote", "---\ntags: [\"a, b]\n---\n", []string{}},
		{"text after quote", "---\ntags: ['a' b, c]\n---\n", []string{}},
		{"collection items skipped", "---\ntags:\n  - a: b\n  - - c\n  - [d]\n  - e\n  -\n---\n", []string{"e"}},
		{"nested tags ignored", "---\ninfo:\n  tags: [a]\n---\n", []string{}},
		{"first tags key wins", "---\ntags: [a]\ntags: [b]\n---\n", []string{"a"}},
		{"later slide frontmatter ignored", "---\ntitle: x\n---\n# A\n\n---\ntags: [b]\n---\n", []string{}},
		{"20 tags at most", "---\ntags: [" + strings.Join(many, ", ") + "]\n---\n", want20},
		{"duplicates do not count", "---\ntags: [a, a, a, " + strings.Join(many[:20], ", ") + ", z]\n---\n", append([]string{"a"}, many[:19]...)},
		{"long tag cut to 64 characters", "---\ntags: [" + long + "]\n---\n", []string{strings.Repeat("長", 64)}},
		{"empty", "", []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := Tags([]byte(tt.md))
			if got == nil {
				t.Fatal("Tags returned nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Tags = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTagsInvalidUTF8(t *testing.T) {
	got := Tags([]byte("---\ntags: [a\xff, b\x00]\n---\n"))
	if !reflect.DeepEqual(got, []string{"a\uFFFD", "b\uFFFD"}) {
		t.Errorf("Tags = %q", got)
	}
	if got := normalizeTag(" B\x00\xff "); got != "b\uFFFD\uFFFD" {
		t.Errorf("normalizeTag = %q", got)
	}
}

func TestIndexBody(t *testing.T) {
	for _, tt := range []struct {
		name, md, want string
	}{
		{"headmatter removed", "---\ntitle: Secret title\ntags: [a]\n---\n# Pitch\n\nBody text\n", "# Pitch\n\nBody text\n"},
		{"later slides kept", "---\ntitle: x\n---\n# A\n\n---\nlayout: end\n---\n# B\n", "# A\n\n---\nlayout: end\n---\n# B\n"},
		{"no headmatter", "# Pitch\n\nBody\n", "# Pitch\n\nBody\n"},
		{"unclosed headmatter kept", "---\ntitle: x\n# Pitch\n", "---\ntitle: x\n# Pitch\n"},
		{"bom and crlf", "\uFEFF---\r\ntitle: x\r\n---\r\n# A\r\nB\r\n", "# A\nB\n"},
		{"invalid utf-8", "# A\xff\xfeB\n", "# A\uFFFDB\n"},
		{"nul", "# A\x00\x00B\n", "# A\uFFFD\uFFFDB\n"},
		{"empty", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := IndexBody([]byte(tt.md))
			if got != tt.want {
				t.Errorf("IndexBody = %q, want %q", got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("IndexBody is not valid UTF-8: %q", got)
			}
		})
	}
}

func TestParseQuery(t *testing.T) {
	for _, tt := range []struct {
		name, q string
		want    []string
	}{
		{"one term", "導入", []string{"導入"}},
		{"spaces", "  cache   導入 ", []string{"cache", "導入"}},
		{"ideographic space", "営業\u3000導入事例", []string{"営業", "導入事例"}},
		{"tabs and newlines", "a\tb\nc", []string{"a", "b", "c"}},
		{"no word breaking", "導入事例の紹介", []string{"導入事例の紹介"}},
		{"duplicates", "cache Cache CACHE x cache", []string{"cache", "x"}},
		{"empty", "", []string{}},
		{"only whitespace", " \u3000\t", []string{}},
		{"8 terms at most", "a b c d e f g h i j", []string{"a", "b", "c", "d", "e", "f", "g", "h"}},
		{"duplicates do not count", "a a a b c d e f g h i", []string{"a", "b", "c", "d", "e", "f", "g", "h"}},
		{"long term cut", strings.Repeat("長", 250), []string{strings.Repeat("長", 200)}},
		{"total length capped", strings.Repeat("a", 150) + " " + strings.Repeat("b", 100) + " c", []string{strings.Repeat("a", 150), strings.Repeat("b", 50)}},
		{"invalid utf-8", "a\xffb", []string{"a\uFFFDb"}},
		{"nul", "a\x00b \x00", []string{"a\uFFFDb", "\uFFFD"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseQuery(tt.q)
			if got == nil {
				t.Fatal("ParseQuery returned nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseQuery(%q) = %q, want %q", tt.q, got, tt.want)
			}
		})
	}
}

func TestFoldASCII(t *testing.T) {
	for in, want := range map[string]string{
		"":              "",
		"cache":         "cache",
		"Cache HIT":     "cache hit",
		"Ärger ΣΑΣ ＡＢＣ": "Ärger ΣΑΣ ＡＢＣ",
		"導入 Sales":      "導入 sales",
		"K\u212a":       "k\u212a", // the Kelvin sign is not ASCII
	} {
		if got := FoldASCII(in); got != want {
			t.Errorf("FoldASCII(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSnippet(t *testing.T) {
	before := strings.Repeat("前", 60)
	after := strings.Repeat("後", 150)
	for _, tt := range []struct {
		name, body string
		terms      []string
		want       string
	}{
		{"japanese inside a word", "# 事例\n\n弊社の導入事例をご紹介します。", []string{"導入"}, "事例 弊社の導入事例をご紹介します。"},
		{"ascii case ignored", "## Layers\n\nThe Cache sits in front of the API.", []string{"cache"}, "Layers The Cache sits in front of the API."},
		{"upper case term", "a cache here", []string{"CACHE"}, "a cache here"},
		{"cut on both sides", before + "導入" + after, []string{"導入"},
			"…" + strings.Repeat("前", 40) + "導入" + strings.Repeat("後", 98) + "…"},
		{"cut after only", "導入" + after, []string{"導入"}, "導入" + strings.Repeat("後", 98) + "…"},
		{"whitespace collapsed and counted once", strings.Repeat("x \n\t ", 30) + "hit", []string{"hit"},
			"…" + strings.TrimPrefix(strings.Repeat(" x", 20), " ") + " hit"},
		{"blank ends are not cut text", "\n\n   hit   \n\n", []string{"hit"}, "hit"},
		{"first occurrence of any term", "alpha beta gamma beta", []string{"gamma", "beta"}, "alpha beta gamma beta"},
		{"long match kept whole", "x " + strings.Repeat("y", 150) + " z", []string{strings.Repeat("y", 150)}, "x " + strings.Repeat("y", 150) + "…"},
		{"no match", "nothing here", []string{"導入"}, ""},
		{"no terms", "text", []string{}, ""},
		{"empty term", "text", []string{""}, ""},
		{"empty body", "", []string{"a"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := Snippet(tt.body, tt.terms)
			if got != tt.want {
				t.Errorf("Snippet = %q, want %q", got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("Snippet is not valid UTF-8: %q", got)
			}
		})
	}
}

func TestSnippetNeverSplitsARune(t *testing.T) {
	body := strings.Repeat("é導😀 ", 100) + "Cache" + strings.Repeat(" 😀導é", 100)
	got := Snippet(body, []string{"cache"})
	if !utf8.ValidString(got) || !strings.Contains(got, "Cache") {
		t.Fatalf("Snippet = %q", got)
	}
	if !strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
		t.Errorf("Snippet = %q, want … on both ends", got)
	}
}

func TestPlainText(t *testing.T) {
	for _, tt := range []struct{ name, body, want string }{
		{"headings, lists and quotes lose their markers",
			"# Title\n## Sub\n- one\n* two\n1. three\n> said", "Title\nSub\none\ntwo\nthree\nsaid"},
		{"a slide's own headmatter goes with its separators",
			"intro\n\n---\nlayout: two-cols\nclass: px-4\n---\n\n## 課題", "intro\n\n\n課題"},
		{"a separator before plain text keeps the text",
			"a\n---\nnot: meta but a sentence\nmore text\n---\nb", "a\nnot: meta but a sentence\nmore text\nb"},
		{"code fences go, the code stays",
			"```ts {2}\nawait cache.delete(id)\n```\n~~~\nx\n~~~", "await cache.delete(id)\nx"},
		{"html and vue tags go, their text stays",
			"<img src=\"/logo.svg\" class=\"w-24\" alt=\"Lumen logo\">\n<div class=\"a\">中身</div>\n<Counter :count=\"10\" />",
			" \n 中身 \n "},
		{"speaker notes stay without the comment marks",
			"<!--\n最初に会社の紹介を三十秒で。\n-->", " \n最初に会社の紹介を三十秒で。\n "},
		{"links, images and emphasis keep their words",
			"See [the docs](https://example.com) and ![a chart](/c.png), **bold** `code` __u__", "See the docs and a chart, bold code u"},
		{"a comparison stays", "a < b and c > d", "a < b and c > d"},
		{"slot lines go", "left\n::right::\nright", "left\nright"},
		{"only the same fence closes a block", "```\na\n~~~\n```\n# b", "a\n~~~\nb"},
		{"a longer fence holds a shorter one", "````md\n```\n````\n# b", "```\nb"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := plainText(tt.body); got != tt.want {
				t.Errorf("plainText = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSnippetLeavesOutMarkup(t *testing.T) {
	body := "# Lumen Analytics\n\n導入のご提案 · Proposal\n\n<img src=\"/logo.svg\" class=\"w-24 mt-8\" alt=\"Lumen logo\">\n\n" +
		"<!--\n最初に会社の紹介を三十秒で。\n-->\n\n---\nlayout: two-cols\n---\n\n## 課題 · Problem\n\n- レポートが週に一度しか出ない\n\n" +
		"```mermaid\nsequenceDiagram\n```"
	if got, want := Snippet(body, []string{"導入"}),
		"Lumen Analytics 導入のご提案 · Proposal 最初に会社の紹介を三十秒で。 課題 · Problem レポートが週に一度しか出ない sequenceDiagram"; got != want {
		t.Errorf("Snippet = %q, want %q", got, want)
	}
	// A word found only in the markup has no text to show.
	if got := Snippet(body, []string{"w-24"}); got != "" {
		t.Errorf("Snippet of a class name = %q, want none", got)
	}
}
