package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/store/sqlite"
)

const tokenUsage = "usage: slidev-spot token create --user <username> --name <name> [--local|--sso]"

// Exit codes of the token command.
const (
	exitFailed = 1 // the command was fine, but it could not make the token
	exitUsage  = 2 // the command line is wrong
)

// runToken runs `slidev-spot token <args>` against the store in DATA_DIR,
// or in PostgreSQL when DATABASE_URL is set, which a running server may be
// using at the same time. On success stdout gets the token and a newline
// and nothing else is written; every failure writes exactly one line to
// stderr. It returns the exit code.
func runToken(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fail := func(prefix string, code int, msg string) int {
		// One line, whatever the message holds.
		msg = strings.Join(strings.Fields(msg), " ")
		fmt.Fprintf(stderr, "%s: %s\n", prefix, msg)
		return code
	}
	if len(args) == 0 {
		return fail("slidev-spot token", exitUsage, "missing subcommand ("+tokenUsage+")")
	}
	if args[0] != "create" {
		return fail("slidev-spot token", exitUsage, fmt.Sprintf("unknown subcommand %q (%s)", args[0], tokenUsage))
	}
	const prefix = "slidev-spot token create"
	usage := func(msg string) int { return fail(prefix, exitUsage, msg+" ("+tokenUsage+")") }

	fs := flag.NewFlagSet(prefix, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	user := fs.String("user", "", "")
	name := fs.String("name", "", "")
	local := fs.Bool("local", false, "")
	sso := fs.Bool("sso", false, "")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, tokenUsage)
			return 0
		}
		return usage(err.Error())
	}
	switch {
	case fs.NArg() > 0:
		return usage(fmt.Sprintf("unexpected argument %q", fs.Arg(0)))
	case *user == "":
		return usage("--user is required")
	case *name == "":
		return usage("--name is required")
	case *local && *sso:
		return usage("--local and --sso can't be used together")
	}
	source := auth.SourceAny
	if *local {
		source = auth.SourceLocal
	} else if *sso {
		source = auth.SourceSSO
	}

	db, err := config.Database(getenv)
	if err != nil {
		return fail(prefix, exitFailed, err.Error())
	}
	dataDir := config.DataDir(getenv)
	if !db.Postgres() {
		// Opening a missing database would create an empty one, so a mistyped
		// DATA_DIR would only say "no account" and leave a stray file behind.
		file := filepath.Join(dataDir, sqlite.FileName)
		if _, err := os.Stat(file); err != nil {
			return fail(prefix, exitFailed, fmt.Sprintf("no database at %s: set DATA_DIR to the server's data directory, or start the server once first", file))
		}
	}
	store, err := openStore(ctx, db, dataDir)
	switch {
	case err != nil && db.Postgres():
		return fail(prefix, exitFailed, err.Error()) // names the database already
	case err != nil:
		return fail(prefix, exitFailed, fmt.Sprintf("open the data in %s: %v", dataDir, err))
	}
	defer store.Close()
	// No password is hashed here, so the cheapest cost spares the hasher's
	// background work.
	users, err := auth.New(store, identity.MinCost, time.Now)
	if err != nil {
		return fail(prefix, exitFailed, err.Error())
	}
	_, raw, err := users.CreateTokenForUsername(ctx, *user, source, *name)
	switch {
	case err == nil:
		fmt.Fprintln(stdout, raw)
		return 0
	case errors.Is(err, auth.ErrNoSuchAccount):
		if source == auth.SourceLocal {
			return fail(prefix, exitFailed, fmt.Sprintf("no local account is named %q", *user))
		}
		kind := map[string]string{auth.SourceAny: "", auth.SourceSSO: "SSO "}[source]
		return fail(prefix, exitFailed, fmt.Sprintf("no %saccount is named %q (an SSO account exists only after its first sign-in)", kind, *user))
	case errors.Is(err, auth.ErrAmbiguousAccount) && source == auth.SourceAny:
		return fail(prefix, exitFailed, fmt.Sprintf("more than one account is named %q; add --local or --sso to pick one", *user))
	case errors.Is(err, auth.ErrAmbiguousAccount):
		// Two SSO accounts from different providers can have the same name.
		return fail(prefix, exitFailed, fmt.Sprintf("more than one SSO account is named %q; sign in as that account and make the token with POST /api/tokens", *user))
	case errors.Is(err, identity.ErrInvalidTokenName):
		return fail(prefix, exitFailed, "--name must be 1 to 64 characters without control characters")
	default:
		return fail(prefix, exitFailed, err.Error())
	}
}
