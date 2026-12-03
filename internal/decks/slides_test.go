package decks_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/riita10069/slidev-spot/internal/decks"
)

type pg = decks.Page

func TestPages(t *testing.T) {
	for _, tt := range []struct {
		name string
		md   string
		want []pg
	}{
		{"empty deck", "", []pg{{1, ""}}},
		{"no separators", "# One\n\ntext\n", []pg{{1, "# One\n\ntext"}}},
		{
			"headmatter is slide 1's frontmatter",
			"---\ntheme: default\ntitle: Deck\n---\n\n# Cover\n\n---\n\n# Two\n",
			[]pg{{1, "# Cover"}, {2, "# Two"}},
		},
		{
			"per-slide frontmatter",
			"# One\n\n---\nlayout: two-cols\nclass: text-center\n---\n\n# Two\n\n---\n\n# Three",
			[]pg{{1, "# One"}, {2, "# Two"}, {3, "# Three"}},
		},
		{
			"--- inside code fences",
			"# One\n\n```md\n---\nlayout: cover\n---\n```\n\n~~~\n---\n~~~\n\n---\n\n# Two",
			[]pg{{1, "# One\n\n```md\n---\nlayout: cover\n---\n```\n\n~~~\n---\n~~~"}, {2, "# Two"}},
		},
		{
			"an unclosed fence is no block",
			"# One\n\n```\ncode\n\n---\n\n# Two",
			[]pg{{1, "# One\n\n```\ncode"}, {2, "# Two"}},
		},
		{
			"--- inside an HTML comment",
			"# One\n\n<!--\n---\nnote\n-->\n\n---\n\n# Two",
			[]pg{{1, "# One\n\n<!--\n---\nnote\n-->"}, {2, "# Two"}},
		},
		{
			"yaml block frontmatter",
			"# One\n\n---\n\n```yaml\nlayout: center\n```\n\n# Two\n\n---\n\n```yml\nhide: true\n```\n\n# Hidden",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"yaml block after --- frontmatter is text",
			"---\nlayout: cover\n---\n\n```yaml\nkey: value\n```",
			[]pg{{1, "```yaml\nkey: value\n```"}},
		},
		{
			"hidden and disabled slides",
			"# One\n\n---\nhide: true\n---\n\n# Hidden\n\n---\ndisabled: yes\n---\n\n# Disabled\n\n---\nhide: false\n---\n\n# Two\n\n---\nhide: 'false'\n---\n\n# Quoted is a string\n\n---\nhide: 0 # no\n---\n\n# Three",
			[]pg{{1, "# One"}, {2, "# Two"}, {3, "# Three"}},
		},
		{
			"YAML values JavaScript reads as false",
			"# One\n\n---\nhide: .nan\n---\n\n# Two\n\n---\nhide: -0.0e3\n---\n\n# Three\n\n---\nhide: 0x0\n---\n\n# Four\n\n---\nhide: ~\n---\n\n# Five",
			[]pg{{1, "# One"}, {2, "# Two"}, {3, "# Three"}, {4, "# Four"}, {5, "# Five"}},
		},
		{
			"an empty block scalar is false",
			"# One\n\n---\nhide: |\nlayout: center\n---\n\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"spaces before the colon",
			"# One\n\n---\nhide : true\n---\n\nA\n\n---\n'disabled'\t: true\n---\n\nB\n\n---\n\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"strings and other truthy values hide",
			"# One\n\n---\nhide: 0b0\n---\n\nA\n\n---\nhide: 0_0\n---\n\nB\n\n---\n\"hide\": true\n---\n\nC\n\n---\ndisabled: |\n  yes\n---\n\nD\n\n---\nhide: 1\n---\n\nE\n\n---\n\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"hidden headmatter slide",
			"---\ntitle: Deck\nhide: true\n---\n\n# Cover\n\n---\n\n# Two",
			[]pg{{1, "# Two"}},
		},
		{
			"nested hide is not the slide's",
			"# One\n\n---\nconfig:\n  hide: true\n---\n\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"src slide is one empty page",
			"# One\n\n---\nsrc: ./more.md\n---\n\nignored\n\n---\n\n# Three",
			[]pg{{1, "# One"}, {2, ""}, {3, "# Three"}},
		},
		{
			"CRLF and BOM",
			"\uFEFF---\r\ntitle: Deck\r\n---\r\n\r\n# One\r\n\r\n---\r\nlayout: end\r\n---\r\n\r\n# Two\r\n",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"speaker notes are kept",
			"# One\n\n<!-- say hello -->\n\n---\n\n# Two\n\n<!--\nlast note\n-->\n",
			[]pg{{1, "# One\n\n<!-- say hello -->"}, {2, "# Two\n\n<!--\nlast note\n-->"}},
		},
		{
			"text right after --- is frontmatter in Slidev",
			"# One\n---\n# Lost\n---\n\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"frontmatter that starts with a comment is dropped, hide too",
			"# One\n---\n<!-- note -->\nhide: true\n---\n\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"---- separates without frontmatter",
			"# One\n----\n# Two",
			[]pg{{1, "# One"}, {2, "# Two"}},
		},
		{
			"trailing separator makes an empty slide",
			"# One\n\n---\n",
			[]pg{{1, "# One"}, {2, ""}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := decks.Pages([]byte(tt.md)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Pages(%q)\n got %+v\nwant %+v", tt.md, got, tt.want)
			}
		})
	}
}

func TestServicePages(t *testing.T) {
	f := setup(t)
	alice, bob, carol := f.user(t, "alice"), f.user(t, "bob"), f.user(t, "carol")
	team := f.group(t, "team", alice, bob)
	d, _ := f.publish(t, alice, "deck", "---\ntitle: Deck\n---\n\n# Cover\n\n---\n\n# Two\n")
	if err := f.svc.SetVisibility(f.ctx, alice, d.ID, decks.VisibilityGroups, []int64{team.ID}); err != nil {
		t.Fatal(err)
	}
	// The pages come from the stored slides.md, never from the dist.
	want := []pg{{1, "# Cover"}, {2, "# Two"}}

	for _, tt := range []struct {
		name   string
		viewer decks.Viewer
		id     string
		ok     bool
	}{
		{"owner", f.viewer(t, alice), d.ID, true},
		{"group member", f.viewer(t, bob), d.ID, true},
		{"outsider", f.viewer(t, carol), d.ID, false},
		{"signed out", decks.Viewer{}, d.ID, false},
		{"missing id", f.viewer(t, alice), "0123456789abcdef", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, pages, err := f.svc.Pages(f.ctx, tt.viewer, tt.id)
			if !tt.ok {
				if !errors.Is(err, decks.ErrNotFound) || got.ID != "" || pages != nil {
					t.Fatalf("Pages = %+v, %v, %v; want ErrNotFound and nothing else", got, pages, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != d.ID || got.Title != "Deck" {
				t.Errorf("deck = %+v", got)
			}
			if !reflect.DeepEqual(pages, want) {
				t.Errorf("pages = %+v, want %+v", pages, want)
			}
		})
	}

	// Hidden and missing give the same error.
	_, _, hidden := f.svc.Pages(f.ctx, f.viewer(t, carol), d.ID)
	_, _, missing := f.svc.Pages(f.ctx, f.viewer(t, carol), "0123456789abcdef")
	if hidden != missing {
		t.Errorf("hidden %v, missing %v", hidden, missing)
	}

	// A deck whose slides.md is gone is an error, not a deck without pages.
	if err := os.Remove(filepath.Join(f.storage.ContentDir(d.ID, d.ContentID), "slides.md")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Pages(f.ctx, f.viewer(t, alice), d.ID); err == nil || errors.Is(err, decks.ErrNotFound) {
		t.Errorf("Pages without slides.md error = %v", err)
	}
}
