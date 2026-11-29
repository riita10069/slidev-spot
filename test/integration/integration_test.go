//go:build integration

// Package integration starts the built bin/slidev-spot as a user would and
// checks it from the outside over HTTP. Run it with `make test-integration`,
// which builds the binary first.
package integration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// binary is relative to this package's directory, where go test runs.
const binary = "../../bin/slidev-spot"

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

	var logs bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"PORT="+strconv.Itoa(appPort),
		"DECKS_PORT="+strconv.Itoa(decksPort),
		"DATA_DIR="+dataDir,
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

	t.Run("data dir and SQLite file", func(t *testing.T) {
		if fi, err := os.Stat(dataDir); err != nil || !fi.IsDir() {
			t.Fatalf("DATA_DIR %s not created: %v", dataDir, err)
		}
		if fi, err := os.Stat(filepath.Join(dataDir, "slidev-spot.db")); err != nil || !fi.Mode().IsRegular() {
			t.Fatalf("SQLite file not created: %v", err)
		}
	})

	var indexHTML string
	t.Run("home page", func(t *testing.T) {
		for _, lang := range []string{"en", "ja"} {
			res, body := get(t, client, app+"/", map[string]string{"Accept-Language": lang})
			if res.StatusCode != http.StatusOK {
				t.Fatalf("GET / (%s) status %d", lang, res.StatusCode)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Errorf("GET / (%s) Content-Type %q, want text/html", lang, ct)
			}
			if !strings.Contains(body, "slidev-spot") {
				t.Errorf("GET / (%s) body has no 'slidev-spot'", lang)
			}
			if want := `<html lang="` + lang + `"`; !strings.Contains(body, want) {
				t.Errorf("GET / (%s) body has no %s", lang, want)
			}
			noCookie(t, "GET / ("+lang+")", res)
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
