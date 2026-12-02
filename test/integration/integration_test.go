//go:build integration

// Package integration starts the built bin/slidev-spot as a user would and
// checks it from the outside over HTTP. Run it with `make test-integration`,
// which builds the binary first.
package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// binary is relative to this package's directory, where go test runs.
const binary = "../../bin/slidev-spot"

const adminPassword = "integration-admin-pw"

const (
	startTimeout = 15 * time.Second
	stopTimeout  = 5 * time.Second
)

func TestProduct(t *testing.T) {
	bin, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("%s is missing; run make test-integration, which builds it: %v", bin, err)
	}

	appPort, decksPort := freePort(t), freePort(t)
	for appPort == decksPort {
		decksPort = freePort(t)
	}
	// Not created yet: the product must create it.
	dataDir := filepath.Join(t.TempDir(), "data")

	var logs syncBuffer
	cmd := exec.Command(bin)
	// SSO off (SC-005): the rig sets OIDC_* for every command.
	cmd.Env = append(envWithoutOIDC(),
		"PORT="+strconv.Itoa(appPort),
		"DECKS_PORT="+strconv.Itoa(decksPort),
		"DATA_DIR="+dataDir,
		"PUBLIC_URL=http://127.0.0.1:"+strconv.Itoa(appPort),
		"DECKS_URL=http://127.0.0.1:"+strconv.Itoa(decksPort),
		"ADMIN_USERNAME=admin",
		"ADMIN_PASSWORD="+adminPassword,
	)
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// exited is closed once the process is gone, after waitErr is set, so
	// every reader, Cleanup included, sees the exit.
	exited := make(chan struct{})
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		cmd.Process.Kill() // fails harmlessly once it has exited
		<-exited
		if t.Failed() {
			t.Logf("product output:\n%s", logs.String())
		}
	})

	app := "http://127.0.0.1:" + strconv.Itoa(appPort)
	decks := "http://127.0.0.1:" + strconv.Itoa(decksPort)
	client := &http.Client{Timeout: 5 * time.Second}

	waitHealthy(t, client, app+"/healthz", exited, &waitErr)

	t.Run("first admin created", func(t *testing.T) {
		out := logs.String()
		if !strings.Contains(out, "created the first admin") || !strings.Contains(out, "username=admin") {
			t.Errorf("no log line for the first admin:\n%s", out)
		}
		if strings.Contains(out, adminPassword) || strings.Contains(out, "$2a$") {
			t.Errorf("the log shows the admin password or its hash:\n%s", out)
		}
	})

	t.Run("data dir and SQLite file", func(t *testing.T) {
		if fi, err := os.Stat(dataDir); err != nil || !fi.IsDir() {
			t.Fatalf("DATA_DIR %s not created: %v", dataDir, err)
		}
		if fi, err := os.Stat(filepath.Join(dataDir, "slidev-spot.db")); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("SQLite file not created: %v", err)
		}
	})

	// noFollow sees the page gate's redirects instead of following them.
	noFollow := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	page := func(t *testing.T, path, token string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("GET", app+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "slidev_spot_session", Value: token})
		}
		res, err := noFollow.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res
	}

	t.Run("signed-out pages go to the sign-in page", func(t *testing.T) {
		for p, want := range map[string]string{
			"/":             "/signin",
			"/admin":        "/signin?next=%2Fadmin",
			"/decks/abc":    "/signin?next=%2Fdecks%2Fabc",
			"/no/such/page": "/signin?next=%2Fno%2Fsuch%2Fpage",
		} {
			res := page(t, p, "")
			if res.StatusCode != http.StatusFound || res.Header.Get("Location") != want {
				t.Errorf("signed-out GET %s = %d %q, want 302 %s", p, res.StatusCode, res.Header.Get("Location"), want)
			}
		}
	})

	var indexHTML string
	t.Run("sign-in page", func(t *testing.T) {
		for _, lang := range []string{"en", "ja"} {
			res, body := get(t, client, app+"/signin", map[string]string{"Accept-Language": lang})
			if res.StatusCode != http.StatusOK {
				t.Fatalf("GET /signin (%s) status %d", lang, res.StatusCode)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Errorf("GET /signin (%s) Content-Type %q, want text/html", lang, ct)
			}
			if !strings.Contains(body, "slidev-spot") {
				t.Errorf("GET /signin (%s) body has no 'slidev-spot'", lang)
			}
			if want := `<html lang="` + lang + `"`; !strings.Contains(body, want) {
				t.Errorf("GET /signin (%s) body has no %s", lang, want)
			}
			noCookie(t, "GET /signin ("+lang+")", res)
			indexHTML = body
		}
	})

	t.Run("JS asset", func(t *testing.T) {
		m := regexp.MustCompile(`<script[^>]*\ssrc="(/assets/[^"]+\.js)"`).FindStringSubmatch(indexHTML)
		if m == nil {
			t.Fatalf("index.html references no /assets/*.js script:\n%s", indexHTML)
		}
		res, body := get(t, client, app+m[1], nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status %d", m[1], res.StatusCode)
		}
		if body == "" {
			t.Errorf("GET %s returned an empty body", m[1])
		}
		if strings.Contains(body, "<html") {
			t.Errorf("GET %s returned HTML, not the script", m[1])
		}
		noCookie(t, "GET "+m[1], res)
	})

	t.Run("healthz has no cookie", func(t *testing.T) {
		res, _ := get(t, client, app+"/healthz", nil)
		noCookie(t, "GET /healthz", res)
	})

	t.Run("decks origin", func(t *testing.T) {
		for _, p := range []string{"/", "/healthz"} {
			res, body := get(t, client, decks+p, nil)
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("decks GET %s status %d, want 404", p, res.StatusCode)
			}
			if strings.Contains(body, "slidev-spot") || strings.Contains(body, "<html") {
				t.Errorf("decks GET %s returned the app's HTML: %q", p, body)
			}
			if strings.TrimSpace(body) == "ok" {
				t.Errorf("decks GET %s returned the app's health check body", p)
			}
			noCookie(t, "decks GET "+p, res)
		}
	})

	// A deck's script on the decks origin (same host, another port, so the
	// browser calls it same-site) gets nothing from the app.
	t.Run("app refuses the decks origin", func(t *testing.T) {
		for _, p := range []string{"/", "/healthz", "/decks/abc"} {
			res, body := get(t, client, app+p, map[string]string{
				"Origin": decks, "Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
			})
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("GET %s from the decks origin status %d, want 403", p, res.StatusCode)
			}
			if strings.Contains(body, "<html") || strings.TrimSpace(body) == "ok" {
				t.Errorf("GET %s from the decks origin returned the app's content: %q", p, body)
			}
		}
	})

	t.Run("sign in, me, sign out", func(t *testing.T) {
		call := func(method, path, body, token string) (*http.Response, string) {
			t.Helper()
			req, err := http.NewRequest(method, app+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Origin", app)
			if body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if token != "" {
				req.AddCookie(&http.Cookie{Name: "slidev_spot_session", Value: token})
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res, string(b)
		}
		if res, body := call("POST", "/api/session", `{"username":"admin","password":"wrong-password"}`, ""); res.StatusCode != http.StatusUnauthorized || !isAPIError(body, "invalid_credentials") {
			t.Errorf("sign in with a wrong password = %d %s, want 401 invalid_credentials", res.StatusCode, body)
		}
		res, body := call("POST", "/api/session", `{"username":"admin","password":"`+adminPassword+`"}`, "")
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("sign in status %d %s", res.StatusCode, body)
		}
		var token string
		for _, c := range res.Cookies() {
			if c.Name == "slidev_spot_session" && c.HttpOnly && c.SameSite == http.SameSiteLaxMode {
				token = c.Value
			}
		}
		if token == "" {
			t.Fatalf("no HttpOnly SameSite=Lax session cookie: %v", res.Header.Values("Set-Cookie"))
		}
		if res := page(t, "/", token); res.StatusCode != http.StatusOK {
			t.Errorf("signed-in GET / = %d, want 200", res.StatusCode)
		}
		if res := page(t, "/signin", token); res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/" {
			t.Errorf("signed-in GET /signin = %d %q, want 302 /", res.StatusCode, res.Header.Get("Location"))
		}
		if res, body := call("GET", "/api/me", "", token); res.StatusCode != http.StatusOK || !strings.Contains(body, `"username":"admin"`) {
			t.Errorf("GET /api/me = %d %s", res.StatusCode, body)
		}
		if res, _ := call("GET", "/api/me", "", token); res.StatusCode != http.StatusOK {
			t.Errorf("GET /api/me again = %d", res.StatusCode)
		}
		if res, body := get(t, client, decks+"/api/me", map[string]string{"Cookie": "slidev_spot_session=" + token}); res.StatusCode != http.StatusNotFound || strings.Contains(body, "admin") {
			t.Errorf("decks GET /api/me with the cookie = %d %s", res.StatusCode, body)
		}
		res, body = call("POST", "/api/tokens", `{"name":"cli"}`, token)
		var apiToken struct{ Token string }
		if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(body), &apiToken) != nil || !strings.HasPrefix(apiToken.Token, "ssp_") {
			t.Fatalf("POST /api/tokens = %d %s", res.StatusCode, body)
		}
		bearer := map[string]string{"Authorization": "Bearer " + apiToken.Token}
		if res, body := call("DELETE", "/api/session", "", token); res.StatusCode != http.StatusNoContent {
			t.Errorf("sign out = %d %s", res.StatusCode, body)
		}
		// The API token outlives the session and needs no Origin.
		if res, body := get(t, client, app+"/api/me", bearer); res.StatusCode != http.StatusOK || !strings.Contains(body, `"username":"admin"`) {
			t.Errorf("GET /api/me with the API token after sign-out = %d %s", res.StatusCode, body)
		}
		if res, body := call("GET", "/api/me", "", token); res.StatusCode != http.StatusUnauthorized || !isAPIError(body, "unauthenticated") {
			t.Errorf("GET /api/me after sign-out = %d %s, want 401 unauthenticated", res.StatusCode, body)
		}
		if res := page(t, "/", token); res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/signin" {
			t.Errorf("GET / after sign-out = %d %q, want 302 /signin", res.StatusCode, res.Header.Get("Location"))
		}
		out := logs.String()
		if !strings.Contains(out, "path=/api/session") {
			t.Errorf("no request log line for /api/session:\n%s", out)
		}
		if strings.Contains(out, adminPassword) || strings.Contains(out, token) || strings.Contains(out, apiToken.Token) {
			t.Errorf("the log shows the password, the session token or the API token:\n%s", out)
		}
	})

	// The operator's command writes to the data the running server uses.
	t.Run("token command", func(t *testing.T) {
		token := func(args ...string) (code int, stdout, stderr string) {
			t.Helper()
			cmd := exec.Command(bin, append([]string{"token", "create"}, args...)...)
			// A PORT the server would refuse: the command reads only DATA_DIR.
			cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir, "PORT=not-a-port")
			var out, errOut bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errOut
			err := cmd.Run()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
		}
		code, out, errOut := token("--user", "admin", "--name", "formica-playbook")
		raw, ok := strings.CutSuffix(out, "\n")
		if code != 0 || errOut != "" || !ok || strings.Contains(raw, "\n") || !strings.HasPrefix(raw, "ssp_") {
			t.Fatalf("token create = exit %d, stdout %q, stderr %q; want one line with the token", code, out, errOut)
		}
		bearer := map[string]string{"Authorization": "Bearer " + raw}
		if res, body := get(t, client, app+"/api/me", bearer); res.StatusCode != http.StatusOK || !strings.Contains(body, `"username":"admin"`) {
			t.Fatalf("GET /api/me with the command's token = %d %s", res.StatusCode, body)
		}

		// The admin sees the token in their list and revokes it there.
		call := func(method, path, body, session string) (*http.Response, string) {
			t.Helper()
			req, err := http.NewRequest(method, app+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Origin", app)
			if body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if session != "" {
				req.AddCookie(&http.Cookie{Name: "slidev_spot_session", Value: session})
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res, string(b)
		}
		res, body := call("POST", "/api/session", `{"username":"admin","password":"`+adminPassword+`"}`, "")
		var session string
		for _, c := range res.Cookies() {
			if c.Name == "slidev_spot_session" {
				session = c.Value
			}
		}
		if res.StatusCode != http.StatusNoContent || session == "" {
			t.Fatalf("sign in = %d %s", res.StatusCode, body)
		}
		res, body = call("GET", "/api/tokens", "", session)
		var list struct {
			Tokens []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"tokens"`
		}
		if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &list) != nil {
			t.Fatalf("GET /api/tokens = %d %s", res.StatusCode, body)
		}
		var id int64
		for _, tok := range list.Tokens {
			if tok.Name == "formica-playbook" {
				id = tok.ID
			}
		}
		if id == 0 || strings.Contains(body, raw) {
			t.Fatalf("GET /api/tokens = %s, want formica-playbook listed without the raw token", body)
		}
		if res, body := call("DELETE", "/api/tokens/"+strconv.FormatInt(id, 10), "", session); res.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE /api/tokens/%d = %d %s", id, res.StatusCode, body)
		}
		if res, body := get(t, client, app+"/api/me", bearer); res.StatusCode != http.StatusUnauthorized || !isAPIError(body, "invalid_token") {
			t.Errorf("GET /api/me with the revoked token = %d %s, want 401 invalid_token", res.StatusCode, body)
		}

		// SC-002: a mistake is one line on stderr and a non-zero exit.
		for _, args := range [][]string{
			{"--user", "nobody", "--name", "formica-playbook"},
			{"--user", "admin"},
		} {
			code, out, errOut := token(args...)
			if code == 0 || out != "" || strings.Count(errOut, "\n") != 1 || !strings.HasSuffix(errOut, "\n") {
				t.Errorf("token create %q = exit %d, stdout %q, stderr %q; want a failure with one stderr line", args, code, out, errOut)
			}
		}
		if out := logs.String(); strings.Contains(out, raw) {
			t.Errorf("the server log shows the command's token:\n%s", out)
		}
	})

	// SC-004: a deck published with a token from the operator's command
	// is kept under DATA_DIR byte for byte.
	t.Run("publish a deck", func(t *testing.T) {
		cmd := exec.Command(bin, "token", "create", "--user", "admin", "--name", "publish")
		cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("token create: %v", err)
		}
		bearer := map[string]string{"Authorization": "Bearer " + strings.TrimSpace(string(out))}

		blob := make([]byte, 300_000)
		rand.Read(blob)
		files := map[string][]byte{
			"index.html":       []byte("<!doctype html><title>Deck</title>"),
			"assets/index.js":  []byte("console.log('deck')"),
			"assets/photo.bin": blob,
			"日本語/ページ.html":     []byte("<p>こんにちは"),
		}
		slides := []byte("---\ntitle: 統合テスト\n---\n\n# One\n\n---\n\n# Two\n")
		publish := func() (int, string) {
			t.Helper()
			body, ct := deckForm(t, "integration", slides, files)
			req, err := http.NewRequest("POST", app+"/api/decks", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", ct)
			req.Header.Set("Authorization", bearer["Authorization"])
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(b)
		}
		status, body := publish()
		var d struct{ ID, Name, Title, URL string }
		if status != http.StatusCreated || json.Unmarshal([]byte(body), &d) != nil ||
			d.Name != "integration" || d.Title != "統合テスト" || d.URL != app+"/decks/"+d.ID {
			t.Fatalf("POST /api/decks = %d %s", status, body)
		}
		if status, body := publish(); status != http.StatusOK || !strings.Contains(body, `"id":"`+d.ID+`"`) {
			t.Fatalf("republish = %d %s, want 200 with id %s", status, body, d.ID)
		}

		res, body := get(t, client, app+"/api/decks", bearer)
		var list struct{ Decks []struct{ ID, Title string } }
		if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &list) != nil ||
			len(list.Decks) != 1 || list.Decks[0].ID != d.ID || list.Decks[0].Title != "統合テスト" {
			t.Fatalf("GET /api/decks = %d %s", res.StatusCode, body)
		}
		if res, body := get(t, client, app+"/api/decks/"+d.ID, nil); res.StatusCode != http.StatusUnauthorized || !isAPIError(body, "unauthenticated") {
			t.Errorf("signed-out GET /api/decks/%s = %d %s", d.ID, res.StatusCode, body)
		}

		// One content directory: the republish removed the first.
		contents, err := filepath.Glob(filepath.Join(dataDir, "decks", d.ID, "*"))
		if err != nil || len(contents) != 1 {
			t.Fatalf("content dirs of the deck = %v, %v; want one", contents, err)
		}
		dir := contents[0]
		if got, err := os.ReadFile(filepath.Join(dir, "slides.md")); err != nil || !bytes.Equal(got, slides) {
			t.Errorf("slides.md = %q, %v", got, err)
		}
		var stored []string
		filepath.WalkDir(filepath.Join(dir, "dist"), func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				rel, _ := filepath.Rel(filepath.Join(dir, "dist"), p)
				stored = append(stored, filepath.ToSlash(rel))
			}
			return nil
		})
		if len(stored) != len(files) {
			t.Errorf("stored files = %q, want %d", stored, len(files))
		}
		for name, want := range files {
			if got, err := os.ReadFile(filepath.Join(dir, "dist", filepath.FromSlash(name))); err != nil || !bytes.Equal(got, want) {
				t.Errorf("dist/%s differs: %v", name, err)
			}
		}
	})

	// SC-005, SC-006, SC-007: decks open on the decks origin only through
	// the frame URL the app gives their owner.
	t.Run("deck frames", func(t *testing.T) {
		tokenFor := func(user string) map[string]string {
			t.Helper()
			cmd := exec.Command(bin, "token", "create", "--user", user, "--name", "frames")
			cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("token create --user %s: %v", user, err)
			}
			return map[string]string{"Authorization": "Bearer " + strings.TrimSpace(string(out))}
		}
		admin := tokenFor("admin")
		send := func(method, url string, body []byte, headers map[string]string) (*http.Response, string) {
			t.Helper()
			req, err := http.NewRequest(method, url, bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res, string(b)
		}
		frames := map[string]string{}
		ids := map[string]string{}
		for _, name := range []string{"a", "b"} {
			body, ct := deckForm(t, "frame-"+name, []byte("# Frame "+name), map[string][]byte{
				"index.html": []byte("<p>deck " + name),
				"shared.txt": []byte("from " + name),
			})
			res, out := send("POST", app+"/api/decks", body, map[string]string{"Content-Type": ct, "Authorization": admin["Authorization"]})
			var d struct{ ID string }
			if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(out), &d) != nil {
				t.Fatalf("publish frame-%s = %d %s", name, res.StatusCode, out)
			}
			res, out = get(t, client, app+"/api/decks/"+d.ID, admin)
			var got struct{ FrameURL string }
			if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(out), &got) != nil ||
				!strings.HasPrefix(got.FrameURL, decks+"/?spot_grant=") {
				t.Fatalf("GET /api/decks/%s = %d %s, want a frameUrl on %s", d.ID, res.StatusCode, out, decks)
			}
			frames[name], ids[name] = got.FrameURL, d.ID
		}

		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		browser := &http.Client{Timeout: 5 * time.Second, Jar: jar}
		for _, name := range []string{"a", "b"} {
			res, body := get(t, browser, frames[name], nil)
			if res.StatusCode != http.StatusOK || body != "<p>deck "+name {
				t.Fatalf("GET frame %s = %d %q", name, res.StatusCode, body)
			}
			var cookie *http.Cookie
			for _, c := range res.Cookies() {
				if c.Name == "slidev_spot_decks" {
					cookie = c
				}
			}
			if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 3600 {
				t.Errorf("frame %s Set-Cookie = %v, want an HttpOnly Lax slidev_spot_decks", name, res.Header.Values("Set-Cookie"))
			}
			if csp := res.Header.Get("Content-Security-Policy"); csp != "frame-ancestors "+app {
				t.Errorf("frame %s CSP = %q", name, csp)
			}
		}
		for _, name := range []string{"a", "b"} {
			referer := map[string]string{"Referer": frames[name]}
			if res, body := get(t, browser, decks+"/shared.txt", referer); res.StatusCode != http.StatusOK || body != "from "+name {
				t.Errorf("GET /shared.txt from frame %s = %d %q", name, res.StatusCode, body)
			}
			if res, body := get(t, browser, decks+"/2", referer); res.StatusCode != http.StatusOK || body != "<p>deck "+name {
				t.Errorf("GET /2 from frame %s = %d %q", name, res.StatusCode, body)
			}
			if res, _ := get(t, browser, decks+"/slides.md", referer); res.StatusCode != http.StatusNotFound {
				t.Errorf("GET /slides.md from frame %s = %d, want 404", name, res.StatusCode)
			}
		}

		// Another user and a visitor get the same 404 without a cookie.
		res, out := send("POST", app+"/api/admin/users", []byte(`{"username":"bob","password":"bob-password-1","role":"user"}`),
			map[string]string{"Content-Type": "application/json", "Authorization": admin["Authorization"]})
		if res.StatusCode != http.StatusCreated {
			t.Fatalf("create bob = %d %s", res.StatusCode, out)
		}
		bob := tokenFor("bob")
		if res, body := get(t, client, app+"/api/decks/"+ids["a"], bob); res.StatusCode != http.StatusNotFound || strings.Contains(body, "spot_grant") {
			t.Errorf("bob's GET /api/decks/%s = %d %s, want 404", ids["a"], res.StatusCode, body)
		}
		bobJar, _ := cookiejar.New(nil)
		bobBrowser := &http.Client{Timeout: 5 * time.Second, Jar: bobJar}
		forged := decks + "/?spot_grant=e30.AAAA"
		var first string
		for who, c := range map[string]*http.Client{"bob": bobBrowser, "a visitor": client} {
			for _, u := range []string{decks + "/", decks + "/shared.txt", decks + "/index.html", forged} {
				res, body := get(t, c, u, nil)
				noCookie(t, who+" GET "+u, res)
				h := res.Header.Clone()
				h.Del("Date")
				got := res.Status + " " + body + " " + strconv.Quote(strings.Join(sortedHeader(h), "|"))
				if first == "" {
					first = got
				}
				if res.StatusCode != http.StatusNotFound || got != first {
					t.Errorf("%s GET %s = %s, want %s", who, u, got, first)
				}
			}
		}

		// The app's session cookie opens no deck, and the app refuses the
		// decks origin's requests even with it.
		res, out = send("POST", app+"/api/session", []byte(`{"username":"admin","password":"`+adminPassword+`"}`),
			map[string]string{"Content-Type": "application/json", "Origin": app})
		var session string
		for _, c := range res.Cookies() {
			if c.Name == "slidev_spot_session" && c.HttpOnly {
				session = c.Value
			}
		}
		if res.StatusCode != http.StatusNoContent || session == "" {
			t.Fatalf("sign in = %d %s %v", res.StatusCode, out, res.Header.Values("Set-Cookie"))
		}
		withSession := func(h map[string]string) map[string]string {
			h["Cookie"] = "slidev_spot_session=" + session
			return h
		}
		for _, p := range []string{"/", "/shared.txt", "/index.html"} {
			if res, body := get(t, client, decks+p, withSession(map[string]string{})); res.StatusCode != http.StatusNotFound || strings.Contains(body, "deck") {
				t.Errorf("decks GET %s with the session cookie = %d %q", p, res.StatusCode, body)
			}
		}
		for _, h := range []map[string]string{
			{"Origin": decks},
			{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"},
		} {
			for _, p := range []string{"/api/me", "/api/decks", "/api/decks/" + ids["a"]} {
				if res, body := get(t, client, app+p, withSession(h)); res.StatusCode != http.StatusForbidden || strings.Contains(body, "spot_grant") {
					t.Errorf("app GET %s with the session cookie and %v = %d %s, want 403", p, h, res.StatusCode, body)
				}
			}
		}
		if res, _ := get(t, client, app+"/api/me", withSession(map[string]string{"Origin": app})); res.StatusCode != http.StatusOK {
			t.Errorf("app GET /api/me with the session cookie = %d, want 200", res.StatusCode)
		}
		if out := logs.String(); strings.Contains(out, "spot_grant") {
			t.Errorf("the log shows a grant:\n%s", out)
		}
	})

<<<<<<< HEAD
	// SC-005: anyone can fetch the CLI, and the package holds only the CLI.
	t.Run("CLI tarball", func(t *testing.T) {
		res, body := get(t, client, app+"/cli/slidev-spot.tgz", nil)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("signed-out GET /cli/slidev-spot.tgz = %d %q, want 200", res.StatusCode, body)
		}
		noCookie(t, "GET /cli/slidev-spot.tgz", res)
		zr, err := gzip.NewReader(strings.NewReader(body))
		if err != nil {
			t.Fatalf("the tarball is not gzip: %v", err)
		}
		tr := tar.NewReader(zr)
		var names []string
=======
	// SC-002: a search finds the owner's deck by its words and its tag,
	// and gives another user a reply equal to one that matches nothing.
	t.Run("search decks", func(t *testing.T) {
		tokenFor := func(user string) map[string]string {
			t.Helper()
			cmd := exec.Command(bin, "token", "create", "--user", user, "--name", "search")
			cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("token create --user %s: %v", user, err)
			}
			return map[string]string{"Authorization": "Bearer " + strings.TrimSpace(string(out))}
		}
		send := func(method, url string, body []byte, headers map[string]string) (*http.Response, string) {
			t.Helper()
			req, err := http.NewRequest(method, url, bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res, string(b)
		}
		admin := tokenFor("admin")
		slides := []byte("---\ntitle: Search case study\ntags: [sales, Field]\n---\n\n# Intro\n\nお客様の導入事例です。\n\n---\n\n# Speed\n\nWe cache everything.\n")
		body, ct := deckForm(t, "search-study", slides, map[string][]byte{"index.html": []byte("<p>study")})
		res, out := send("POST", app+"/api/decks", body, map[string]string{"Content-Type": ct, "Authorization": admin["Authorization"]})
		var d struct {
			ID, Title string
			Tags      []string
		}
		if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(out), &d) != nil || !slices.Equal(d.Tags, []string{"sales", "field"}) {
			t.Fatalf("publish = %d %s", res.StatusCode, out)
		}

		search := func(who map[string]string, params ...string) (*http.Response, string) {
			t.Helper()
			v := url.Values{}
			for i := 0; i+1 < len(params); i += 2 {
				v.Add(params[i], params[i+1])
			}
			return get(t, client, app+"/api/decks?"+v.Encode(), who)
		}
		type found struct {
			Decks []struct {
				ID, Snippet string
				Tags        []string
			}
		}
		for _, tt := range []struct {
			params  []string
			snippet string
		}{
			{[]string{"q", "導入"}, "お客様の導入事例です。"},
			{[]string{"q", "CACHE 導入"}, "導入事例"},
			{[]string{"tag", "sales"}, ""},
			{[]string{"q", "speed", "tag", "field"}, "Speed"},
		} {
			res, out := search(admin, tt.params...)
			var got found
			if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(out), &got) != nil || len(got.Decks) != 1 ||
				got.Decks[0].ID != d.ID || !strings.Contains(got.Decks[0].Snippet, tt.snippet) || (tt.snippet == "" && got.Decks[0].Snippet != "") {
				t.Errorf("admin's search %q = %d %s", tt.params, res.StatusCode, out)
			}
		}
		if res, out := search(admin, "q", strings.Repeat("x", 1025)); res.StatusCode != http.StatusBadRequest || !isAPIError(out, "invalid_request") {
			t.Errorf("a q over 1024 bytes = %d %s, want 400", res.StatusCode, out)
		}

		res, out = send("POST", app+"/api/admin/users", []byte(`{"username":"carol","password":"carol-password-1","role":"user"}`),
			map[string]string{"Content-Type": "application/json", "Authorization": admin["Authorization"]})
		if res.StatusCode != http.StatusCreated {
			t.Fatalf("create carol = %d %s", res.StatusCode, out)
		}
		carol := tokenFor("carol")
		emptyRes, empty := search(carol, "q", "zzz-nothing")
		if emptyRes.StatusCode != http.StatusOK || empty != `{"decks":[]}`+"\n" {
			t.Fatalf("carol's search for nothing = %d %q", emptyRes.StatusCode, empty)
		}
		for _, params := range [][]string{{"q", "導入"}, {"tag", "sales"}, {"q", d.Title}, {"q", "cache", "tag", "field"}} {
			res, out := search(carol, params...)
			if res.StatusCode != emptyRes.StatusCode || out != empty || strings.Contains(out, d.ID) || strings.Contains(out, d.Title) {
				t.Errorf("carol's search %q = %d %q, want %d %q", params, res.StatusCode, out, emptyRes.StatusCode, empty)
			}
		}
	})

	// The CLI is the server's own npm package, which npx runs from
	// /cli/slidev-spot.tgz; here node runs it unpacked, against the server.
	t.Run("CLI from the server publishes a deck", func(t *testing.T) {
		res, pkg := get(t, client, app+"/cli/slidev-spot.tgz", nil)
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/gzip" {
			t.Fatalf("GET /cli/slidev-spot.tgz signed out = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
		}
		cli := t.TempDir()
		zr, err := gzip.NewReader(strings.NewReader(pkg))
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(zr)
>>>>>>> origin/main
		var manifest []byte
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
<<<<<<< HEAD
				t.Fatalf("reading the tarball after %q: %v", names, err)
			}
			names = append(names, h.Name)
			if h.Name == "package/package.json" {
				if manifest, err = io.ReadAll(tr); err != nil {
					t.Fatal(err)
				}
			}
		}
		// npm always packs these top-level documents when they exist.
		doc := regexp.MustCompile(`(?i)^package/(readme|license|licence)(\.[a-z]+)?$`)
		testFile := regexp.MustCompile(`(?i)(^|/)(tests?|__tests__)/|\.(test|spec)\.`)
		for _, n := range names {
			allowed := n == "package/package.json" || strings.HasPrefix(n, "package/dist/") || doc.MatchString(n)
			if !allowed || strings.Contains(n, "node_modules") || testFile.MatchString(n) {
				t.Errorf("the tarball holds %q; want only package/package.json, package/dist/... and README/LICENSE", n)
			}
		}
		var pkg struct {
			Name                 string            `json:"name"`
			Bin                  map[string]string `json:"bin"`
			Dependencies         map[string]any    `json:"dependencies"`
			OptionalDependencies map[string]any    `json:"optionalDependencies"`
			PeerDependencies     map[string]any    `json:"peerDependencies"`
		}
		if manifest == nil || json.Unmarshal(manifest, &pkg) != nil {
			t.Fatalf("no readable package/package.json in %q: %s", names, manifest)
		}
		if pkg.Name != "slidev-spot" {
			t.Errorf("package.json name = %q, want slidev-spot", pkg.Name)
		}
		if bin := pkg.Bin["slidev-spot"]; bin == "" || !slices.Contains(names, path.Join("package", bin)) {
			t.Errorf("package.json bin = %v, want slidev-spot pointing at a file in %q", pkg.Bin, names)
		}
		if len(pkg.Dependencies)+len(pkg.OptionalDependencies)+len(pkg.PeerDependencies) != 0 {
			t.Errorf("package.json has dependencies: %s", manifest)
		}
	})

	// SC-004, SC-005: an agent publishes with the served CLI through npx, as
	// the README tells it to, and a token the server refuses never shows.
	t.Run("publish with npx", func(t *testing.T) {
		npx, err := exec.LookPath("npx")
		if err != nil {
			t.Fatalf("npx is not on PATH (%v); this test needs Node.js 22 or later with npm", err)
		}
		if _, err := exec.LookPath("node"); err != nil {
			t.Fatalf("node is not on PATH (%v); this test needs Node.js 22 or later", err)
		}
		cmd := exec.Command(bin, "token", "create", "--user", "admin", "--name", "npx")
		cmd.Env = append(os.Environ(), "DATA_DIR="+dataDir)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("token create: %v", err)
		}
		token := strings.TrimSpace(string(out))
		bearer := map[string]string{"Authorization": "Bearer " + token}

		// A prebuilt deck outside the repository, named after its directory.
		deck := filepath.Join(t.TempDir(), "npx-deck")
		blob := make([]byte, 50_000)
		rand.Read(blob)
		slides := []byte("---\ntitle: npx で置いた資料\n---\n\n# One\n")
		files := map[string][]byte{
			"index.html":       []byte("<!doctype html><title>npx</title><script src=\"/assets/app.js\"></script>"),
			"assets/app.js":    []byte("console.log('npx deck')"),
			"assets/photo.bin": blob,
		}
		write := func(p string, b []byte) {
			t.Helper()
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(filepath.Join(deck, "slides.md"), slides)
		for name, b := range files {
			write(filepath.Join(deck, "dist", filepath.FromSlash(name)), b)
		}

		// A fresh npm cache: npx keeps a package fetched from a URL under
		// <cache>/_npx and would run a stale CLI from an earlier build whose
		// server had the same port. The CLI has no dependencies, so npm needs
		// nothing but the tarball URL.
		cache, cwd := t.TempDir(), t.TempDir()
		npxPublish := func(token string, args ...string) (code int, stdout, stderr string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, npx, append([]string{"-y", app + "/cli/slidev-spot.tgz", "publish", deck, "--prebuilt", filepath.Join(deck, "dist")}, args...)...)
			cmd.Dir = cwd
			cmd.Env = append(os.Environ(),
				"SLIDEV_SPOT_URL="+app,
				"SLIDEV_SPOT_TOKEN="+token,
				"npm_config_cache="+cache,
				"npm_config_update_notifier=false",
			)
			var o, e bytes.Buffer
			cmd.Stdout, cmd.Stderr = &o, &e
			err := cmd.Run()
			if ctx.Err() != nil {
				t.Fatalf("npx did not finish within 2 minutes; stdout %q, stderr %q", o.String(), e.String())
			}
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			return cmd.ProcessState.ExitCode(), o.String(), e.String()
		}

		code, stdout, stderr := npxPublish(token, "--json")
		var d struct{ ID, Name, Title, URL string }
		line, ok := strings.CutSuffix(stdout, "\n")
		if code != 0 || !ok || strings.Contains(line, "\n") || json.Unmarshal([]byte(line), &d) != nil || d.ID == "" || d.URL == "" {
			t.Fatalf("npx publish --json = exit %d, stdout %q, stderr %q; want exit 0 and one JSON object with id and url", code, stdout, stderr)
		}
		if d.URL != app+"/decks/"+d.ID || d.Name != "npx-deck" || d.Title != "npx で置いた資料" {
			t.Errorf("npx publish --json = %s, want url %s/decks/<id>, name npx-deck and the slides' title", line, app)
		}

		res, body := get(t, client, app+"/api/decks/"+d.ID, bearer)
		var got struct{ ID, Name, Title, FrameURL string }
		if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil ||
			got.ID != d.ID || got.Name != "npx-deck" || !strings.HasPrefix(got.FrameURL, decks+"/?spot_grant=") {
			t.Fatalf("GET /api/decks/%s = %d %s, want the deck with a frameUrl on %s", d.ID, res.StatusCode, body, decks)
		}
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		browser := &http.Client{Timeout: 5 * time.Second, Jar: jar}
		if res, body := get(t, browser, got.FrameURL, nil); res.StatusCode != http.StatusOK || body != string(files["index.html"]) {
			t.Fatalf("GET the frame URL = %d %q, want dist/index.html", res.StatusCode, body)
		}
		for name, want := range files {
			res, body := get(t, browser, decks+"/"+name, map[string]string{"Referer": got.FrameURL})
			if res.StatusCode != http.StatusOK || body != string(want) {
				t.Errorf("decks GET /%s = %d, %d bytes; want 200 and dist/%s byte for byte (%d bytes)", name, res.StatusCode, len(body), name, len(want))
			}
		}

		// Revoke the token with itself, then try it and a token the server
		// never made.
		res, body = get(t, client, app+"/api/tokens", bearer)
		var list struct {
			Tokens []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"tokens"`
		}
		if res.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &list) != nil {
			t.Fatalf("GET /api/tokens = %d %s", res.StatusCode, body)
		}
		var id int64
		for _, tok := range list.Tokens {
			if tok.Name == "npx" {
				id = tok.ID
			}
		}
		req, err := http.NewRequest("DELETE", app+"/api/tokens/"+strconv.FormatInt(id, 10), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", bearer["Authorization"])
		res, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if id == 0 || res.StatusCode != http.StatusNoContent {
			t.Fatalf("revoking the npx token (id %d) = %d", id, res.StatusCode)
		}
		unknown := "ssp_" + strings.Repeat("x", 43)
		for _, c := range []struct {
			what, token string
			json        bool
		}{
			{"the revoked token", token, false},
			{"the revoked token", token, true},
			{"an unknown token", unknown, false},
		} {
			var args []string
			if c.json {
				args = []string{"--json"}
			}
			code, stdout, stderr := npxPublish(c.token, args...)
			all := stdout + stderr
			if code == 0 || strings.Count(all, "\n") != 1 || !strings.HasSuffix(all, "\n") || strings.Contains(all, c.token) {
				t.Errorf("npx publish %v with %s = exit %d, stdout %q, stderr %q; want a failure in one line without the token", args, c.what, code, stdout, stderr)
			}
			if c.json && (stderr != "" || !isAPIError(stdout, "invalid_token")) {
				t.Errorf("npx publish --json with %s: stdout %q, stderr %q; want {\"error\":{\"code\":\"invalid_token\",...}} on stdout only", c.what, stdout, stderr)
			}
		}
		if res, body := get(t, client, app+"/api/decks", bearer); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET /api/decks with the revoked token = %d %s, want 401", res.StatusCode, body)
		}
		if out := logs.String(); strings.Contains(out, token) {
			t.Errorf("the server log shows the npx token:\n%s", out)
=======
				t.Fatal(err)
			}
			rel, ok := strings.CutPrefix(h.Name, "package/")
			if !ok || h.Typeflag != tar.TypeReg || !filepath.IsLocal(rel) {
				t.Fatalf("unexpected entry %q in the CLI package", h.Name)
			}
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			if rel == "package.json" {
				manifest = b
			}
			if err := os.MkdirAll(filepath.Join(cli, filepath.Dir(rel)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cli, rel), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var meta struct {
			Name string            `json:"name"`
			Bin  map[string]string `json:"bin"`
		}
		if json.Unmarshal(manifest, &meta) != nil || meta.Name != "slidev-spot" || meta.Bin["slidev-spot"] == "" {
			t.Fatalf("the package's package.json = %s", manifest)
		}

		deck := filepath.Join(t.TempDir(), "cli-talk")
		for path, body := range map[string]string{
			"slides.md":        "---\ntitle: Made with the CLI\ntags: [cli-made]\n---\n\n# Hello\n\n振り返りの資料です。\n",
			"dist/index.html":  "<p>cli",
			"dist/assets/a.js": "console.log(1)",
		} {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(deck, path)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(deck, path), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		tokenCmd := exec.Command(bin, "token", "create", "--user", "admin", "--name", "cli")
		tokenCmd.Env = append(os.Environ(), "DATA_DIR="+dataDir)
		tok, err := tokenCmd.Output()
		if err != nil {
			t.Fatalf("token create: %v", err)
		}
		token := strings.TrimSpace(string(tok))
		run := func(envToken string, args ...string) string {
			t.Helper()
			cmd := exec.Command("node", append([]string{filepath.Join(cli, meta.Bin["slidev-spot"])}, args...)...)
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "SLIDEV_SPOT_URL="+app, "SLIDEV_SPOT_TOKEN="+envToken)
			var out, errOut bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errOut
			if err := cmd.Run(); err != nil {
				t.Fatalf("slidev-spot %v: %v\n%s", args, err, errOut.String())
			}
			return out.String()
		}
		publish := func() string {
			t.Helper()
			return run(token, "publish", "--prebuilt", filepath.Join(deck, "dist"))
		}
		out := publish()
		m := regexp.MustCompile(`^Published "Made with the CLI" as cli-talk \[cli-made\]\n` + regexp.QuoteMeta(app) + `/decks/([^/\n]+)\n$`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("slidev-spot publish printed %q", out)
		}
		if out := publish(); !strings.HasPrefix(out, `Replaced "Made with the CLI" as cli-talk`) || !strings.Contains(out, "/decks/"+m[1]+"\n") {
			t.Errorf("publishing again printed %q, want the same deck replaced", out)
		}
		bearer := map[string]string{"Authorization": "Bearer " + token}
		res, body := get(t, client, app+"/api/decks?q="+url.QueryEscape("振り返り"), bearer)
		if res.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"`+m[1]+`"`) || !strings.Contains(body, "振り返りの資料です。") {
			t.Errorf("searching for the CLI's deck = %d %s", res.StatusCode, body)
		}
		// The CLI finds it too, with --token winning over a wrong variable.
		want := "Made with the CLI [cli-made]\n  " + app + "/decks/" + m[1] + "\n  Hello 振り返りの資料です。\n"
		if out := run("ssp_wrong", "search", "振り返り", "--tag", "cli-made", "--token", token); out != want {
			t.Errorf("slidev-spot search printed %q, want %q", out, want)
>>>>>>> origin/main
		}
	})

	t.Run("SIGTERM", func(t *testing.T) {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case <-exited:
			if waitErr != nil {
				t.Fatalf("exit after SIGTERM: %v", waitErr)
			}
		case <-time.After(stopTimeout):
			t.Fatalf("still running %s after SIGTERM", stopTimeout)
		}
	})
}

// Without ADMIN_PASSWORD on an empty DATA_DIR the product cannot create the
// first admin: it says which variable is missing in one line and exits
// non-zero before it listens.
func TestStartWithoutAdminPassword(t *testing.T) {
	bin, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	cmd := exec.Command(bin)
	cmd.Env = append(envWithoutOIDC(),
		"PORT="+strconv.Itoa(port),
		"DECKS_PORT="+strconv.Itoa(freePort(t)),
		"DATA_DIR="+filepath.Join(t.TempDir(), "data"),
		"ADMIN_USERNAME=admin",
		"ADMIN_PASSWORD=",
	)
	done := make(chan struct{})
	var out []byte
	go func() { out, err = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(startTimeout):
		cmd.Process.Kill()
		<-done
		t.Fatalf("still running %s without ADMIN_PASSWORD; output:\n%s", startTimeout, out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() == 0 {
		t.Fatalf("exit = %v, want a non-zero exit code; output:\n%s", err, out)
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "ADMIN_PASSWORD is not set; it is required to create the first admin") {
		t.Fatalf("output is not one line naming ADMIN_PASSWORD:\n%s", out)
	}
}

// envWithoutOIDC is this process's environment without the OIDC_*
// variables, so the product starts with single sign-on off.
func envWithoutOIDC() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OIDC_") {
			env = append(env, kv)
		}
	}
	return env
}

// syncBuffer collects the product's output while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// freePort asks the kernel for a port that is free now. The product binds it
// a moment later, so another process could take it in between; that is rare
// enough for a test.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// waitHealthy polls url until it answers 200 with body "ok", failing if the
// process exits first or startTimeout passes.
func waitHealthy(t *testing.T, client *http.Client, url string, exited <-chan struct{}, waitErr *error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), startTimeout)
	defer cancel()
	var last string
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		res, err := client.Do(req)
		if err == nil {
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode == http.StatusOK && string(b) == "ok" {
				return
			}
			last = res.Status + " " + strconv.Quote(string(b))
		} else {
			last = err.Error()
		}
		select {
		case <-exited:
			t.Fatalf("product exited before /healthz was ok: %v", *waitErr)
		case <-ctx.Done():
			t.Fatalf("/healthz not 200 ok within %s; last: %s", startTimeout, last)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func get(t *testing.T, client *http.Client, url string, header map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	return res, string(b)
}

func noCookie(t *testing.T, what string, res *http.Response) {
	t.Helper()
	if c := res.Header.Values("Set-Cookie"); len(c) > 0 {
		t.Errorf("%s set cookies: %q", what, c)
	}
}

// isAPIError reports whether body is the /api error shape
// {"error":{"code":code,"message":"<sentence>"}} with a non-empty message.
func isAPIError(body, code string) bool {
	var e struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	return json.Unmarshal([]byte(body), &e) == nil && e.Error != nil && e.Error.Code == code && e.Error.Message != ""
}

// deckForm is the multipart body of a publish: the name, slides.md and a
// gzip tar of the files.
func deckForm(t *testing.T, name string, slides []byte, files map[string][]byte) ([]byte, string) {
	t.Helper()
	var dist bytes.Buffer
	zw := gzip.NewWriter(&dist)
	tw := tar.NewWriter(zw)
	for p, b := range files {
		if err := tw.WriteHeader(&tar.Header{Name: p, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(b))}); err != nil {
			t.Fatal(err)
		}
		tw.Write(b)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("name", name)
	w, _ := mw.CreateFormFile("slides", "slides.md")
	w.Write(slides)
	w, _ = mw.CreateFormFile("dist", "dist.tgz")
	w.Write(dist.Bytes())
	mw.Close()
	return body.Bytes(), mw.FormDataContentType()
}

// sortedHeader lists the header's fields as name: values, sorted.
func sortedHeader(h http.Header) []string {
	var out []string
	for k, v := range h {
		out = append(out, k+": "+strings.Join(v, ", "))
	}
	slices.Sort(out)
	return out
}
