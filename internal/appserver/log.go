package appserver

import (
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
)

// logRequests logs one line per request with only its method, path, status
// and duration: never headers (Cookie, Set-Cookie), the query, or the body,
// so no password or session token reaches the log; a share link's token in
// the path is left out too (see logPath). /healthz is polled by probes and
// is not logged.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		log.Info("request",
			"method", r.Method,
			"path", logPath(r.URL.Path),
			"status", sw.status,
			"ms", time.Since(start).Milliseconds())
	})
}

// tokenPaths are the paths that end in a share link's raw token.
var tokenPaths = []string{"/s/", sharedPrefix}

// logPath is p as the log shows it: a path to a share link's token,
// /s/<token> or /api/shared/<token> (the prefix in any case, as given or
// once cleaned), becomes "/s/{token}" or "/api/shared/{token}", so no
// token reaches the log.
func logPath(p string) string {
	for _, c := range []string{p, path.Clean(p)} {
		for _, prefix := range tokenPaths {
			if rest, ok := cutPrefixFold(c, prefix); ok && rest != "" {
				return prefix + "{token}"
			}
		}
	}
	return p
}

// cutPrefixFold is strings.CutPrefix with the prefix matched without
// regard to case.
func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return s[len(prefix):], true
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
