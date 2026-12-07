//go:build integration

package integration

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// deckTables are the tables that hold rows of a deck, each with the column
// naming it.
var deckTables = []struct{ table, column string }{
	{"decks", "id"},
	{"deck_versions", "deck_id"},
	{"share_links", "deck_id"},
	{"deck_views", "deck_id"},
	{"deck_groups", "deck_id"},
	{"deck_search", "deck_id"},
}

// deckRows counts the rows of deck id in each of deckTables.
func deckRows(t *testing.T, db *productDB, id string) map[string]int {
	t.Helper()
	n := map[string]int{}
	for _, dt := range deckTables {
		var c int
		if err := db.db.QueryRow(db.rebind("SELECT count(*) FROM "+dt.table+" WHERE "+dt.column+" = ?"), id).Scan(&c); err != nil {
			t.Fatalf("counting %s of %s: %v", dt.table, id, err)
		}
		n[dt.table] = c
	}
	return n
}

// publishVersion publishes a new version of the deck of word that bearer
// published with publishAs, with the same files, and checks it is version n.
func (p *product) publishVersion(t *testing.T, bearer map[string]string, word string, n int) {
	t.Helper()
	slides := []byte("---\ntitle: " + title(word) + "\n---\n\n# Figures, version " + strconv.Itoa(n) + "\n")
	body, ct := deckForm(t, "deck-"+word, slides, map[string][]byte{
		"index.html":  []byte("<p>deck " + word),
		word + ".txt": []byte("file " + word),
	})
	a := p.do(t, newClient(t, "publisher"), "POST", p.app+"/api/decks", body,
		map[string]string{"Content-Type": ct, "Authorization": bearer["Authorization"]})
	var d struct{ Version int }
	if a.status != http.StatusOK || json.Unmarshal([]byte(a.body), &d) != nil || d.Version != n {
		t.Fatalf("publish version %d of deck-%s = %d %s", n, word, a.status, a.body)
	}
}

// TestDelete deletes one of two decks, each with two versions, a share
// link, a group visibility and views, with its owner's token, on the
// database and deck files make test-integration chose: every row and file
// of the deck goes, the other deck keeps all of its own, and after a
// restart on the same data the deleted deck is still missing, the other
// still opens and the startup sweep finds nothing to clean up.
func TestDelete(t *testing.T) {
	p := startProduct(t, "")
	admin := p.token(t, "admin")
	userIDs := map[string]int64{}
	for _, u := range []string{"aiko", "ben"} {
		var got apiUser
		p.sendJSON(t, admin, "POST", "/api/admin/users", `{"username":"`+u+`","password":"`+u+`-password-1","role":"user"}`, http.StatusCreated, &got)
		userIDs[u] = got.ID
	}
	var sales apiGroup
	p.sendJSON(t, admin, "POST", "/api/admin/groups", `{"name":"sales"}`, http.StatusCreated, &sales)
	for _, u := range []string{"aiko", "ben"} {
		p.sendJSON(t, admin, "PUT", "/api/admin/groups/"+strconv.FormatInt(sales.ID, 10)+"/members/"+strconv.FormatInt(userIDs[u], 10), "", http.StatusNoContent, nil)
	}
	aiko, ben := p.token(t, "aiko"), p.token(t, "ben")
	benBrowser := p.signIn(t, "ben", "ben-password-1")

	// Two decks of aiko's, each with everything a deck can have.
	ids := map[string]string{}
	tokens := map[string]string{}
	for _, word := range []string{"quince", "medlar"} {
		id := p.publishAs(t, aiko, word)
		p.publishVersion(t, aiko, word, 2)
		p.setVisibility(t, aiko, id, "groups", sales.ID)
		tokens[word] = p.createLink(t, aiko, id).token
		key := viewKey(t, "ben: GET /api/decks/"+id, p.getAs(t, benBrowser, p.app+"/api/decks/"+id, nil))
		if a := p.openView(t, benBrowser, key); a.status != http.StatusNoContent {
			t.Fatalf("ben: POST /api/views of %s = %d %s, want 204", word, a.status, a.body)
		}
		ids[word] = id
	}
	gone, kept := ids["quince"], ids["medlar"]

	db := openProductDB(t, p.dataDir)
	before := map[string]map[string]int{}
	files := map[string][]string{}
	for word, id := range ids {
		before[word] = deckRows(t, db, id)
		for table, n := range before[word] {
			// Two versions; one of everything else.
			want := 1
			if table == "deck_versions" {
				want = 2
			}
			if n != want {
				t.Fatalf("before the delete, %s has %d rows of %s, want %d", table, n, word, want)
			}
		}
		files[word] = p.files.list(t, "decks/"+id)
		// Two contents, each with slides.md, index.html and <word>.txt.
		if len(files[word]) != 6 {
			t.Fatalf("before the delete, the files of %s are %v, want two versions' slides.md and dist", word, files[word])
		}
	}

	// Aiko deletes quince with her token, as the CLI does.
	if a := p.do(t, newClient(t, "aiko by token"), "DELETE", p.app+"/api/decks/"+gone, nil, aiko); a.status != http.StatusNoContent || a.body != "" {
		t.Fatalf("DELETE /api/decks/{id} = %d %q, want 204 with no body", a.status, a.body)
	}

	// What is left of each deck in the database and the deck files, then
	// and after a restart on the same data.
	check := func(t *testing.T, p *product, when string) {
		t.Helper()
		db := openProductDB(t, p.dataDir)
		if rows := deckRows(t, db, gone); slices.ContainsFunc(slices.Collect(maps.Values(rows)), func(n int) bool { return n != 0 }) {
			t.Errorf("%s: the deleted deck still has rows: %v", when, rows)
		}
		if left := p.files.list(t, "decks/"+gone); len(left) != 0 {
			t.Errorf("%s: the deleted deck still has files: %v", when, left)
		}
		if rows := deckRows(t, db, kept); !maps.Equal(rows, before["medlar"]) {
			t.Errorf("%s: the other deck has rows %v, want %v as before", when, rows, before["medlar"])
		}
		if got := p.files.list(t, "decks/"+kept); !slices.Equal(got, files["medlar"]) {
			t.Errorf("%s: the other deck has files %v, want %v as before", when, got, files["medlar"])
		}

		// The deleted deck answers as a deck that never was, its share link
		// as one that never was; the other opens by its page and its link.
		for _, c := range []struct {
			name string
			h    map[string]string
		}{{"aiko", aiko}, {"ben", ben}, {"the admin", admin}} {
			for _, path := range []string{"", "/versions", "/versions/1", "/stats", "/links", "/visibility"} {
				theirs := p.getAs(t, newClient(t, c.name), p.app+"/api/decks/"+gone+path, c.h)
				missing := p.getAs(t, newClient(t, c.name), p.app+"/api/decks/"+missingID+path, c.h)
				if theirs.status != http.StatusNotFound || !isAPIError(theirs.body, "not_found") || theirs.without(gone) != missing.without(missingID) {
					t.Errorf("%s: %s: GET /api/decks/{deleted}%s =\n%s\nwant the answer for a missing deck\n%s", when, c.name, path, theirs.without(gone), missing.without(missingID))
				}
			}
		}
		visitor := newClient(t, "link holder")
		if a := p.getAs(t, visitor, p.app+"/api/shared/"+tokens["quince"], nil); a.status != http.StatusNotFound || !isAPIError(a.body, "not_found") {
			t.Errorf("%s: GET /api/shared/<deleted deck's link> = %d %s, want 404 not_found", when, a.status, a.body)
		}
		p.openFrame(t, visitor, p.sharedFrame(t, visitor, tokens["medlar"], title("medlar")), "medlar")
		frame, a := p.frameOf(t, benBrowser, kept)
		if frame == "" {
			t.Fatalf("%s: ben: GET /api/decks/{other} = %d %s, want its frame", when, a.status, a.body)
		}
		p.openFrame(t, benBrowser, frame, "medlar")
		var list struct{ Decks []struct{ ID string } }
		p.sendJSON(t, aiko, "GET", "/api/decks", "", http.StatusOK, &list)
		if len(list.Decks) != 1 || list.Decks[0].ID != kept {
			t.Errorf("%s: aiko's decks = %+v, want only %s", when, list.Decks, kept)
		}
	}
	check(t, p, "after the delete")

	// Stopped and started again on the same DATA_DIR, database and files:
	// healthy, the startup sweep had nothing to remove and logged no error.
	p = p.restart(t)
	out := p.logs.String()
	for _, bad := range []string{"level=ERROR", "removed leftover deck files"} {
		if strings.Contains(out, bad) {
			t.Errorf("after the restart the product logged %q:\n%s", bad, hideSecrets(out))
		}
	}
	check(t, p, "after a restart")
}
