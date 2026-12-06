// Command slidev-spot serves the app origin and the decks origin from one
// process.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/riita10069/slidev-spot/internal/appserver"
	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/decksorigin"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/oidc"
	"github.com/riita10069/slidev-spot/internal/store/postgres"
	"github.com/riita10069/slidev-spot/internal/store/s3"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
	"github.com/riita10069/slidev-spot/internal/usage"
	"github.com/riita10069/slidev-spot/internal/web"
)

// shutdownTimeout, plus the at most 3 s the usage recorder then takes to
// write its last counts, stays below docker stop's default 10s grace
// period so the forced close and the store close run before SIGKILL.
const shutdownTimeout = 6 * time.Second

func main() {
	start := time.Now()
	// `slidev-spot token ...` works on the data and exits; it never serves.
	if len(os.Args) > 1 && os.Args[1] == "token" {
		os.Exit(runToken(context.Background(), os.Args[2:], os.Getenv, os.Stdout, os.Stderr))
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(start, log); err != nil {
		log.Error("slidev-spot stopped", "err", err)
		os.Exit(1)
	}
}

func run(start time.Time, log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Before anything else, so a database that cannot be reached stops the
	// start in one line. Opening also migrates.
	store, err := openStore(ctx, cfg.Database, cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() {
		if err := store.Close(); err != nil {
			log.Error("close store", "err", err)
		}
	}()
	// Closed before the store (defers run last first), after serve
	// returned, so the counts of the last requests are written.
	recorder := usage.NewRecorder(store, time.Now, log)
	defer recorder.Close()

	// Before the first admin is created, so a bucket that cannot be
	// reached stops the start in one line.
	deckFiles, err := openFiles(ctx, cfg)
	if err != nil {
		return err
	}

	users, err := auth.New(store, identity.DefaultCost, time.Now)
	if err != nil {
		return err
	}
	admin, created, err := users.Bootstrap(ctx, os.Getenv)
	if err != nil {
		return err
	}
	if created {
		log.Info("created the first admin", "username", admin.Username)
	}
	go deleteExpired(ctx, log, "sessions", users.DeleteExpiredSessions)

	deckService := decks.New(store, deckFiles, time.Now, log)
	go deleteExpired(ctx, log, "share links", deckService.DeleteExpiredLinks)
	oauthService := oauth.New(store, cfg.PublicURL, time.Now)
	go deleteExpired(ctx, log, "OAuth codes, tokens and unused clients", oauthService.DeleteExpired)
	// The key is kept in the store, so open decks survive a restart.
	grants, err := decks.LoadGrants(ctx, store, time.Now)
	if err != nil {
		return err
	}
	views := decks.NewViews(deckService, grants)
	// Before serving, so no upload is being written.
	// A failure leaves only unused files behind, so the server still starts.
	removed, err := deckService.Sweep(ctx)
	if err != nil {
		log.Error("sweep deck files", "err", err)
	}
	if removed > 0 {
		log.Info("removed leftover deck files", "count", removed)
	}
	// Decks published before the search index was added get into it. A
	// failure leaves them out of searches only, so the server still starts.
	indexed, err := deckService.Reindex(ctx)
	if err != nil {
		log.Error("index decks", "err", err)
	}
	if indexed > 0 {
		log.Info("indexed decks", "count", indexed)
	}

	appLn, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.Port))
	if err != nil {
		return err
	}
	decksLn, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.DecksPort))
	if err != nil {
		appLn.Close()
		return err
	}

	// The provider is contacted lazily, at the first sign-in, so one that
	// is down does not keep the server from starting.
	var provider *oidc.Provider
	if cfg.OIDC.Enabled() {
		provider = oidc.New(oidc.Config{
			Issuer:       cfg.OIDC.Issuer,
			ClientID:     cfg.OIDC.ClientID,
			ClientSecret: cfg.OIDC.ClientSecret,
		})
	}

	var ready atomic.Bool
	origins := []origin{
		{appLn, newServer(appserver.New(appserver.Options{
			UI:         web.Dist(),
			Ready:      &ready,
			Ping:       func(ctx context.Context) error { return errors.Join(store.Ping(ctx), deckFiles.Ping(ctx)) },
			Users:      users,
			Decks:      deckService,
			PublicURL:  cfg.PublicURL,
			DecksURL:   cfg.DecksURL,
			Grants:     grants,
			Views:      views,
			OIDC:       provider,
			OAuth:      oauthService,
			CLITarball: web.CLITarball(),
			Log:        log,
			Usage:      recorder,
			KPIs:       usage.NewService(store, time.Now),
		}))},
		{decksLn, newServer(decksorigin.New(decksorigin.Options{
			Decks:     deckService,
			Files:     deckFiles,
			Grants:    grants,
			DecksURL:  cfg.DecksURL,
			PublicURL: cfg.PublicURL,
			Log:       log,
		}))},
	}
	// The listeners are bound, so connections made from here on wait in the
	// backlog until Serve picks them up.
	ready.Store(true)
	attrs := []any{
		"port", cfg.Port,
		"decks_port", cfg.DecksPort,
		"public_url", cfg.PublicURL,
		"decks_url", cfg.DecksURL,
		"data_dir", cfg.DataDir,
	}
	if cfg.Database.Postgres() {
		attrs = append(attrs, "database", "postgres", "database_url", cfg.Database.Redacted())
	} else {
		attrs = append(attrs, "database", "sqlite")
	}
	if cfg.S3.Enabled() {
		// Never the access key or the secret.
		attrs = append(attrs, "files", "s3", "s3_endpoint", cfg.S3.Endpoint, "s3_bucket", cfg.S3.Bucket)
	} else {
		attrs = append(attrs, "files", "volume")
	}
	if cfg.OIDC.Enabled() {
		// The issuer only, without any password in it: the client secret
		// is never logged.
		issuer, _ := url.Parse(cfg.OIDC.Issuer) // config.Load checked it
		attrs = append(attrs, "oidc_issuer", issuer.Redacted())
	}
	log.Info("ready", append(attrs, "startup_ms", time.Since(start).Milliseconds())...)
	return serve(ctx, log, &ready, origins)
}

// repository is what the server needs of the store: *sqlite.Store or
// *postgres.Store.
type repository interface {
	auth.Repository
	decks.Repository
	oauth.Repository
	usage.Repository
	Ping(ctx context.Context) error
	Close() error
}

// openStore opens and migrates PostgreSQL when db names it, and otherwise
// the SQLite file in dataDir. An error opening PostgreSQL is one line that
// names the database without its password.
func openStore(ctx context.Context, db config.DB, dataDir string) (repository, error) {
	if !db.Postgres() {
		s, err := sqlite.Open(ctx, dataDir)
		if err != nil {
			return nil, err
		}
		return s, nil
	}
	s, err := postgres.Open(ctx, db.URL)
	if err != nil {
		// postgres.Open already leaves its password out; this also
		// catches it as written in the URL, should a driver repeat that.
		msg := err.Error()
		for _, secret := range db.Secrets() {
			msg = strings.ReplaceAll(msg, secret, "xxxxx")
		}
		return nil, fmt.Errorf("cannot reach PostgreSQL at %s: %s", db.Redacted(), strings.Join(strings.Fields(msg), " "))
	}
	return s, nil
}

// s3CheckTimeout bounds the startup check of the bucket.
const s3CheckTimeout = 15 * time.Second

// openFiles returns the deck files: in the S3 bucket when one is
// configured, after checking that it can be reached, and otherwise in
// DATA_DIR.
func openFiles(ctx context.Context, cfg config.Config) (decks.Files, error) {
	if !cfg.S3.Enabled() {
		return decks.NewStorage(cfg.DataDir), nil
	}
	files, err := s3.New(cfg.S3, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, s3CheckTimeout)
	defer cancel()
	// Ping's error has no keys, and config.Load refused an endpoint with
	// a user part.
	if err := files.Ping(ctx); err != nil {
		return nil, fmt.Errorf("cannot reach S3 bucket %s at %s: %w", cfg.S3.Bucket, cfg.S3.Endpoint, err)
	}
	return files, nil
}

// expirySweepEvery is how often expired sessions, share links and OAuth
// codes and tokens are deleted; lookups already ignore them, so this only
// keeps the tables small.
const expirySweepEvery = time.Hour

// deleteExpired calls del now and then every expirySweepEvery until ctx is
// done, logging how many expired rows of what it deleted.
func deleteExpired(ctx context.Context, log *slog.Logger, what string, del func(context.Context) (int64, error)) {
	t := time.NewTicker(expirySweepEvery)
	defer t.Stop()
	for {
		n, err := del(ctx)
		if err != nil && ctx.Err() == nil {
			log.Error("delete expired "+what, "err", err)
		} else if n > 0 {
			log.Info("deleted expired "+what, "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type origin struct {
	ln  net.Listener
	srv *http.Server
}

// serve serves every origin until ctx is done or one of them fails. It then
// clears ready and shuts all origins down together within shutdownTimeout,
// forcing connections closed after that. After a forced close a handler may
// still be finishing when serve returns.
func serve(ctx context.Context, log *slog.Logger, ready *atomic.Bool, origins []origin) error {
	serveErr := make(chan error, len(origins))
	var serving sync.WaitGroup
	for _, o := range origins {
		serving.Go(func() {
			if err := o.srv.Serve(o.ln); !errors.Is(err, http.ErrServerClosed) {
				serveErr <- fmt.Errorf("serve %s: %w", o.ln.Addr(), err)
			}
		})
	}

	var runErr error
	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case runErr = <-serveErr:
		log.Error("shutting down after a server failed", "err", runErr)
	}
	ready.Store(false)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	errs := make([]error, len(origins))
	var stopping sync.WaitGroup
	for i, o := range origins {
		stopping.Go(func() {
			if err := o.srv.Shutdown(shutdownCtx); err != nil {
				// Shutdown gave up waiting; Close cuts the remaining connections.
				errs[i] = errors.Join(fmt.Errorf("shutdown %s: %w", o.ln.Addr(), err), o.srv.Close())
			}
		})
	}
	stopping.Wait()
	serving.Wait()
	return errors.Join(append([]error{runErr}, errs...)...)
}

func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
