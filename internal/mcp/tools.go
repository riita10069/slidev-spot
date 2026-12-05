package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// instructions tell the client's model what the server is for.
const instructions = "slidev-spot keeps Slidev decks. Find decks with search_decks, read their pages " +
	"with read_deck (each page has a URL to cite), and change who may see one of your own decks with set_visibility."

// Limits of the tools' replies.
const (
	maxSearchResults = 20
	maxReadBytes     = 100 << 10 // of page Markdown in one read_deck reply
	maxQueryBytes    = 1024      // as GET /api/decks?q=
)

// Texts of the tool errors. missingDeck is the one answer for a deck that
// does not exist and for one the user may not see, in every tool, so no
// answer tells the two apart.
const (
	missingDeck   = "No deck with this deck_id was found. Check the id, or use search_decks to find the deck_id of a deck you can see."
	notOwner      = "Only the deck's owner can change who sees it."
	needDeckID    = "deck_id is required: use search_decks to find the deck_id of a deck."
	needQuery     = "Give a query (words to find), a tag, or both."
	invalidLevel  = `level must be one of "private" (only you), "groups" (members of the groups you name), "signed_in" (everyone signed in) or "public" (everyone).`
	groupsNotHere = `groups goes only with level "groups". Leave groups out for this level.`
)

// tool runs one tool with its arguments (a JSON object) for the user. An
// error is unexpected (the store failed); what the caller can fix is a
// result with isError.
type tool func(s *Server, ctx context.Context, user identity.User, args json.RawMessage) (toolResult, error)

var tools = map[string]tool{
	"search_decks":   (*Server).searchDecks,
	"read_deck":      (*Server).readDeck,
	"set_visibility": (*Server).setVisibility,
}

// toolKinds is the kind of operation a call of each tool that succeeds is
// counted as: one read_deck is one open, whatever pages it reads.
var toolKinds = map[string]string{
	"search_decks":   usage.Search,
	"read_deck":      usage.Open,
	"set_visibility": usage.Visibility,
}

type toolDef struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations map[string]any  `json:"annotations"`
}

// toolList is the answer of tools/list. The names and the arguments are a
// contract with the clients; keep them.
var toolList = []toolDef{
	{
		Name:  "search_decks",
		Title: "Search decks",
		Description: "Find the decks you may see by words and/or a tag. Every word must occur in the deck's title, text or tags; case is ignored. " +
			"Returns up to 20 decks, title matches first, each with its deck_id (id), title, tags, URL and a snippet of the matching text; more is true when there are others (add words to narrow).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"query":{"type":"string","description":"Words that must all occur. May be empty when tag is given."},` +
			`"tag":{"type":"string","description":"Only decks with this tag."}},` +
			`"additionalProperties":false}`),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false},
	},
	{
		Name:  "read_deck",
		Title: "Read a deck",
		Description: "Read the Markdown of a deck's pages, as Slidev shows them, with each page's URL to cite. Get deck_id from search_decks. " +
			"Without from_page and to_page it reads the whole deck; a long deck is cut at about 100 KB, and next_from_page then says where to go on.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"deck_id":{"type":"string","description":"The id of a deck, from search_decks."},` +
			`"from_page":{"type":"integer","minimum":1,"description":"The first page to read, from 1. Default 1."},` +
			`"to_page":{"type":"integer","minimum":1,"description":"The last page to read. Default: the last page."}},` +
			`"required":["deck_id"],"additionalProperties":false}`),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false},
	},
	{
		Name:  "set_visibility",
		Title: "Set who sees a deck",
		Description: "Change who may see one of your own decks. Get deck_id from search_decks. " +
			"level is private (only you), groups (members of the groups you name), signed_in (everyone signed in) or public (everyone, signed out too). " +
			"With level groups, give groups: names of groups you are a member of; if you do not know them, call with level groups and no groups, and the error lists your groups.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"deck_id":{"type":"string","description":"The id of your deck, from search_decks."},` +
			`"level":{"type":"string","enum":["private","groups","signed_in","public"],"description":"Who may see the deck."},` +
			`"groups":{"type":"array","items":{"type":"string"},"description":"Only with level groups: names of your groups. Write local:<name> or idp:<name> when two of your groups share a name."}},` +
			`"required":["deck_id","level"],"additionalProperties":false}`),
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
	},
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolResult struct {
	Content           []textContent `json:"content"`
	StructuredContent any           `json:"structuredContent,omitempty"`
	IsError           bool          `json:"isError"`
}

// done is a tool's answer: v as structured content and, for clients that
// read only text, as JSON text.
func done(v any) toolResult {
	return toolResult{Content: []textContent{{"text", string(marshal(v))}}, StructuredContent: v}
}

// failed is a tool's answer that says what went wrong and what to try.
func failed(text string) toolResult {
	return toolResult{Content: []textContent{{"text", text}}, IsError: true}
}

// decodeArgs decodes the arguments into v, a struct whose fields are all
// that the tool takes. What does not fit is the text of an error.
func decodeArgs(args json.RawMessage, v any, names string) (string, bool) {
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		return "", true
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		return typeErr.Field + " must be " + typeName(typeErr.Type.String()) + ".", false
	}
	if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return "Unknown argument " + field + ". This tool takes " + names + ".", false
	}
	return "The arguments are not valid. This tool takes " + names + ".", false
}

func typeName(goType string) string {
	switch strings.TrimPrefix(goType, "*") {
	case "string":
		return "a string"
	case "float64":
		return "a whole number"
	case "[]string":
		return "a list of strings"
	}
	return "of another type"
}

func (s *Server) deckURL(id string) string { return s.publicURL + "/decks/" + id }

type searchHit struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	URL     string   `json:"url"`
	Snippet string   `json:"snippet"`
}

type searchReply struct {
	Decks []searchHit `json:"decks"`
	More  bool        `json:"more"`
}

func (s *Server) searchDecks(ctx context.Context, user identity.User, args json.RawMessage) (toolResult, error) {
	var in struct {
		Query *string `json:"query"`
		Tag   *string `json:"tag"`
	}
	if text, ok := decodeArgs(args, &in, "query and tag"); !ok {
		return failed(text), nil
	}
	var q, tag string
	if in.Query != nil {
		q = *in.Query
	}
	if in.Tag != nil {
		tag = *in.Tag
	}
	if strings.TrimSpace(q) == "" && strings.TrimSpace(tag) == "" {
		return failed(needQuery), nil
	}
	if len(q) > maxQueryBytes || !utf8.ValidString(q) {
		return failed(fmt.Sprintf("query is too long: keep it under %d bytes.", maxQueryBytes)), nil
	}
	viewer, err := s.decks.ViewerOf(ctx, user)
	if err != nil {
		return toolResult{}, err
	}
	results, err := s.decks.Search(ctx, viewer, q, tag)
	if err != nil {
		return toolResult{}, err
	}
	out := searchReply{Decks: []searchHit{}, More: len(results) > maxSearchResults}
	for _, r := range results[:min(len(results), maxSearchResults)] {
		out.Decks = append(out.Decks, searchHit{ID: r.ID, Title: r.Title, Tags: r.Tags, URL: s.deckURL(r.ID), Snippet: r.Snippet})
	}
	return done(out), nil
}

type pageJSON struct {
	Page     int    `json:"page"`
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
	// Truncated is set when the page alone is over the size cap and its
	// Markdown is cut.
	Truncated bool `json:"truncated,omitempty"`
}

type readReply struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	URL       string     `json:"url"`
	PageCount int        `json:"page_count"`
	Pages     []pageJSON `json:"pages"`
	// NextFromPage is where to go on when the size cap cut the pages
	// short; 0 (left out) when they are all there.
	NextFromPage int `json:"next_from_page,omitempty"`
}

func (s *Server) readDeck(ctx context.Context, user identity.User, args json.RawMessage) (toolResult, error) {
	var in struct {
		DeckID string `json:"deck_id"`
		// Numbers, so 3.0 is page 3 as JSON Schema's integer allows.
		FromPage *float64 `json:"from_page"`
		ToPage   *float64 `json:"to_page"`
	}
	if text, ok := decodeArgs(args, &in, "deck_id, from_page and to_page"); !ok {
		return failed(text), nil
	}
	if in.DeckID == "" {
		return failed(needDeckID), nil
	}
	from, to := 1, 0 // 0: the last page
	for _, p := range []struct {
		name string
		v    *float64
		n    *int
	}{{"from_page", in.FromPage, &from}, {"to_page", in.ToPage, &to}} {
		if p.v == nil {
			continue
		}
		if *p.v != math.Trunc(*p.v) {
			return failed(p.name + " must be a whole number."), nil
		}
		if *p.v < 1 {
			return failed("Pages are numbered from 1: give from_page and to_page of 1 or more."), nil
		}
		*p.n = int(min(*p.v, math.MaxInt32))
	}
	if to != 0 && to < from {
		return failed("to_page must not be less than from_page."), nil
	}
	viewer, err := s.decks.ViewerOf(ctx, user)
	if err != nil {
		return toolResult{}, err
	}
	d, pages, err := s.decks.Pages(ctx, viewer, in.DeckID)
	if errors.Is(err, decks.ErrNotFound) {
		return failed(missingDeck), nil
	}
	if err != nil {
		return toolResult{}, err
	}
	n := len(pages)
	if from > n {
		return failed(fmt.Sprintf("The deck has %d pages. Give from_page from 1 to %d.", n, n)), nil
	}
	if to == 0 || to > n {
		to = n
	}
	out := readReply{ID: d.ID, Title: d.Title, URL: s.deckURL(d.ID), PageCount: n, Pages: []pageJSON{}}
	size := 0
	for _, p := range pages[from-1 : to] {
		md := p.Markdown
		if size+len(md) > maxReadBytes {
			if len(out.Pages) > 0 {
				out.NextFromPage = p.Number
				break
			}
			// One page over the cap: its start, and on to the next page.
			out.Pages = append(out.Pages, pageJSON{Page: p.Number, URL: s.pageURL(d.ID, p.Number), Markdown: cutBytes(md, maxReadBytes), Truncated: true})
			if p.Number < to {
				out.NextFromPage = p.Number + 1
			}
			break
		}
		size += len(md)
		out.Pages = append(out.Pages, pageJSON{Page: p.Number, URL: s.pageURL(d.ID, p.Number), Markdown: md})
	}
	return done(out), nil
}

func (s *Server) pageURL(id string, n int) string { return s.deckURL(id) + "/" + strconv.Itoa(n) }

// cutBytes returns the longest start of s of at most n bytes that ends on
// a whole UTF-8 character.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

type visibilityReply struct {
	ID     string           `json:"id"`
	Level  decks.Visibility `json:"level"`
	Groups []string         `json:"groups"`
}

func (s *Server) setVisibility(ctx context.Context, user identity.User, args json.RawMessage) (toolResult, error) {
	var in struct {
		DeckID string   `json:"deck_id"`
		Level  string   `json:"level"`
		Groups []string `json:"groups"`
	}
	if text, ok := decodeArgs(args, &in, "deck_id, level and groups"); !ok {
		return failed(text), nil
	}
	if in.DeckID == "" {
		return failed(needDeckID), nil
	}
	level, err := decks.ParseVisibility(in.Level)
	if err != nil {
		return failed(invalidLevel), nil
	}
	if level != decks.VisibilityGroups && len(in.Groups) > 0 {
		return failed(groupsNotHere), nil
	}
	viewer, err := s.decks.ViewerOf(ctx, user)
	if err != nil {
		return toolResult{}, err
	}
	d, err := s.decks.Get(ctx, viewer, in.DeckID)
	if errors.Is(err, decks.ErrNotFound) {
		return failed(missingDeck), nil
	}
	if err != nil {
		return toolResult{}, err
	}
	if d.OwnerID != user.ID {
		return failed(notOwner), nil
	}
	var ids []int64
	if level == decks.VisibilityGroups {
		mine, err := s.decks.Groups(ctx, user)
		if err != nil {
			return toolResult{}, err
		}
		if ids, err = resolveGroups(mine, in.Groups); err != nil {
			return failed(err.Error()), nil
		}
	}
	err = s.decks.SetVisibility(ctx, user, d.ID, level, ids)
	switch {
	case errors.Is(err, decks.ErrNotFound):
		return failed(missingDeck), nil
	case errors.Is(err, decks.ErrInvalidGroups):
		// The user left a group meanwhile.
		return failed("You are no longer a member of one of those groups. Try again."), nil
	case err != nil:
		return toolResult{}, err
	}
	got, groups, err := s.decks.Visibility(ctx, user, d.ID)
	if errors.Is(err, decks.ErrNotFound) {
		return failed(missingDeck), nil
	}
	if err != nil {
		return toolResult{}, err
	}
	out := visibilityReply{ID: d.ID, Level: got, Groups: []string{}}
	for _, g := range groups {
		out.Groups = append(out.Groups, g.Name)
	}
	return done(out), nil
}

// resolveGroups returns the IDs of the named groups among mine, the user's
// own. A name is a group's name, or local:<name> or idp:<name> to pick one
// of two groups of that name. The error's text says which name failed and
// lists the user's groups.
func resolveGroups(mine []identity.Group, names []string) ([]int64, error) {
	if len(mine) == 0 {
		return nil, errors.New(`You are not a member of any group, so level "groups" cannot be used. Choose private, signed_in or public.`)
	}
	if len(names) == 0 {
		return nil, errors.New(`Level "groups" needs at least one name in groups. ` + yourGroups(mine))
	}
	ids := make([]int64, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		var source identity.GroupSource
		for _, src := range []identity.GroupSource{identity.GroupLocal, identity.GroupIdP} {
			if rest, ok := strings.CutPrefix(name, string(src)+":"); ok && hasGroup(mine, rest, src) {
				name, source = rest, src
			}
		}
		var found []identity.Group
		for _, g := range mine {
			if g.Name == name && (source == "" || g.Source == source) {
				found = append(found, g)
			}
		}
		switch len(found) {
		case 0:
			return nil, fmt.Errorf("You are not a member of a group named %q. %s", name, yourGroups(mine))
		case 1:
			ids = append(ids, found[0].ID)
		default:
			return nil, fmt.Errorf("Two of your groups are named %q, one local and one from the identity provider. Write %q or %q to choose one.",
				name, "local:"+name, "idp:"+name)
		}
	}
	return ids, nil
}

func hasGroup(mine []identity.Group, name string, src identity.GroupSource) bool {
	for _, g := range mine {
		if g.Name == name && g.Source == src {
			return true
		}
	}
	return false
}

// yourGroups lists the user's groups as groups accepts them: a name shared
// by two groups is written with its source.
func yourGroups(mine []identity.Group) string {
	count := map[string]int{}
	for _, g := range mine {
		count[g.Name]++
	}
	names := make([]string, len(mine))
	for i, g := range mine {
		name := g.Name
		if count[name] > 1 {
			name = string(g.Source) + ":" + name
		}
		names[i] = strconv.Quote(name)
	}
	return "Your groups are " + strings.Join(names, ", ") + "."
}
