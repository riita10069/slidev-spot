package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/riita10069/slidev-spot/internal/appserver"
	"github.com/riita10069/slidev-spot/internal/decksorigin"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestServeAndShutdown(t *testing.T) {
	store, err := sqlite.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	var ready atomic.Bool
	appLn, decksLn := listen(t), listen(t)
	origins := []origin{
		{appLn, newServer(appserver.New(appserver.Options{UI: fstest.MapFS{}, Ready: &ready, Ping: store.Ping}))},
		{decksLn, newServer(decksorigin.New())},
	}
	ready.Store(true)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, slog.New(slog.DiscardHandler), &ready, origins) }()

	app := "http://" + appLn.Addr().String()
	decks := "http://" + decksLn.Addr().String()
	if code, body := get(t, app+"/healthz"); code != 200 || body != "ok" {
		t.Fatalf("app /healthz = %d %q, want 200 ok", code, body)
	}
	if code, _ := get(t, decks+"/healthz"); code != 404 {
		t.Fatalf("decks /healthz = %d, want 404", code)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after cancel")
	}
	if ready.Load() {
		t.Error("ready still set after shutdown")
	}
	for _, addr := range []string{app, decks} {
		if _, err := http.Get(addr + "/healthz"); err == nil {
			t.Errorf("%s still accepts requests after shutdown", addr)
		}
	}
}

func TestServeStopsAllWhenOneFails(t *testing.T) {
	var ready atomic.Bool
	ready.Store(true)
	good, broken := listen(t), listen(t)
	broken.Close() // Serve on a closed listener fails at once.
	origins := []origin{
		{good, newServer(decksorigin.New())},
		{broken, newServer(decksorigin.New())},
	}

	done := make(chan error, 1)
	go func() { done <- serve(context.Background(), slog.New(slog.DiscardHandler), &ready, origins) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("serve() = nil, want the listener error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after a server failed")
	}
	if ready.Load() {
		t.Error("ready still set after a server failed")
	}
	if _, err := http.Get("http://" + good.Addr().String() + "/"); err == nil {
		t.Error("the healthy origin still accepts requests")
	}
}
