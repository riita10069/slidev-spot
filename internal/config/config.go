// Package config reads the server settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Config is the server configuration.
type Config struct {
	Port      int    // app origin port (PORT)
	DecksPort int    // decks origin port (DECKS_PORT)
	DataDir   string // directory for the SQLite file and deck files (DATA_DIR)
	PublicURL string // external URL of the app origin (PUBLIC_URL)
	DecksURL  string // external URL of the decks origin (DECKS_URL)
	OIDC      OIDC   // single sign-on through an OpenID Connect provider
	S3        S3     // deck files in an S3-compatible bucket instead of DATA_DIR
	Database  DB     // PostgreSQL instead of the SQLite file in DATA_DIR
}

// S3 names the S3-compatible bucket that keeps the deck files. Endpoint,
// Bucket, AccessKeyID and SecretAccessKey are all set, or all are empty and
// the deck files stay in DATA_DIR.
type S3 struct {
	Endpoint        string // S3_ENDPOINT: scheme://host[:port], http meaning no TLS
	Bucket          string // S3_BUCKET
	AccessKeyID     string // S3_ACCESS_KEY_ID
	SecretAccessKey string // S3_SECRET_ACCESS_KEY
	Region          string // S3_REGION, optional
}

// Enabled reports whether the deck files are kept in S3.
func (s S3) Enabled() bool { return s.Endpoint != "" }

// OIDC names the OpenID Connect provider and this app's client at it. All
// three fields are set, or all are empty and SSO is off.
type OIDC struct {
	Issuer       string // OIDC_ISSUER, without a trailing slash
	ClientID     string // OIDC_CLIENT_ID
	ClientSecret string // OIDC_CLIENT_SECRET
}

// Enabled reports whether SSO is configured.
func (o OIDC) Enabled() bool { return o.Issuer != "" }

// DB names the database: PostgreSQL at URL, or SQLite in DATA_DIR when
// URL is empty.
type DB struct {
	URL string // DATABASE_URL: postgres:// or postgresql://
}

// Postgres reports whether the data is kept in PostgreSQL.
func (d DB) Postgres() bool { return d.URL != "" }

// Redacted returns the URL for logs: scheme, user, host, port and
// database, with the password hidden and without the query, which may
// hold a password too. It is empty for SQLite.
func (d DB) Redacted() string {
	u, err := url.Parse(d.URL)
	if err != nil || d.URL == "" {
		return "" // Database refused it
	}
	u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = "", false, "", ""
	return u.Redacted()
}

// Secrets returns the password of the URL as it is written and decoded,
// in the user part and in a password query parameter, so error text can
// be scrubbed of them.
func (d DB) Secrets() []string {
	u, err := url.Parse(d.URL)
	if err != nil {
		return nil
	}
	var out []string
	add := func(s string) {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if pw, ok := u.User.Password(); ok {
		add(pw)
		// As written: the user part is what comes before the last @ of
		// the authority, and the password follows its first colon.
		_, authority, _ := strings.Cut(d.URL, "//")
		if end := strings.IndexAny(authority, "/?#"); end >= 0 {
			authority = authority[:end]
		}
		if at := strings.LastIndex(authority, "@"); at >= 0 {
			if _, raw, ok := strings.Cut(authority[:at], ":"); ok {
				add(raw)
			}
		}
	}
	for _, pw := range u.Query()["password"] {
		add(pw)
	}
	return out
}

// Database reads DATABASE_URL and nothing else, so the token command works
// whatever the other variables hold. Its errors never contain the value.
func Database(getenv func(string) string) (DB, error) {
	v := getenv("DATABASE_URL")
	if v == "" {
		return DB{}, nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || !strings.Contains(v, "://") {
		return DB{}, errors.New("DATABASE_URL must be a postgres:// or postgresql:// URL")
	}
	return DB{URL: v}, nil
}

// Load builds a Config from getenv, applying defaults for empty values.
func Load(getenv func(string) string) (Config, error) {
	port, err := parsePort(getenv, "PORT", 3000)
	if err != nil {
		return Config{}, err
	}
	decksPort, err := parsePort(getenv, "DECKS_PORT", 3001)
	if err != nil {
		return Config{}, err
	}
	if port == decksPort {
		return Config{}, fmt.Errorf("PORT and DECKS_PORT must differ, both are %d", port)
	}
	cfg := Config{
		Port:      port,
		DecksPort: decksPort,
		DataDir:   DataDir(getenv),
		PublicURL: orDefault(getenv("PUBLIC_URL"), fmt.Sprintf("http://localhost:%d", port)),
		DecksURL:  orDefault(getenv("DECKS_URL"), fmt.Sprintf("http://localhost:%d", decksPort)),
	}
	app, err := Origin("PUBLIC_URL", cfg.PublicURL)
	if err != nil {
		return Config{}, err
	}
	decks, err := Origin("DECKS_URL", cfg.DecksURL)
	if err != nil {
		return Config{}, err
	}
	// Deck SPAs carry their uploader's JavaScript; on the app's origin it
	// would run with the app's cookies and API.
	if app == decks {
		return Config{}, fmt.Errorf("PUBLIC_URL and DECKS_URL must be different origins, both are %s", app)
	}
	// Decks are served at the root of their origin, where frame URLs point.
	if u, _ := url.Parse(cfg.DecksURL); (u.Path != "" && u.Path != "/") || strings.ContainsAny(cfg.DecksURL, "?#") || u.User != nil {
		// Not the value itself: a user part may hold a password.
		return Config{}, errors.New("DECKS_URL must have no path, query, fragment or user")
	}
	if cfg.OIDC, err = loadOIDC(getenv); err != nil {
		return Config{}, err
	}
	if cfg.S3, err = loadS3(getenv); err != nil {
		return Config{}, err
	}
	if cfg.Database, err = Database(getenv); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// DataDir returns DATA_DIR, or ./data when it is empty. It reads nothing
// else, so the token command works whatever the other variables hold.
func DataDir(getenv func(string) string) string {
	return orDefault(getenv("DATA_DIR"), "./data")
}

// loadOIDC reads the three OIDC variables. Its errors never contain the
// client secret.
func loadOIDC(getenv func(string) string) (OIDC, error) {
	o := OIDC{
		Issuer:       getenv("OIDC_ISSUER"),
		ClientID:     getenv("OIDC_CLIENT_ID"),
		ClientSecret: getenv("OIDC_CLIENT_SECRET"),
	}
	set, err := together("OIDC", [][2]string{
		{"OIDC_ISSUER", o.Issuer}, {"OIDC_CLIENT_ID", o.ClientID}, {"OIDC_CLIENT_SECRET", o.ClientSecret},
	})
	if !set || err != nil {
		return OIDC{}, err
	}
	o.Issuer = strings.TrimRight(o.Issuer, "/")
	if _, err := Origin("OIDC_ISSUER", o.Issuer); err != nil {
		return OIDC{}, err
	}
	return o, nil
}

// loadS3 reads the S3 variables. Its errors never contain the access key or
// the secret.
func loadS3(getenv func(string) string) (S3, error) {
	s := S3{
		Endpoint:        getenv("S3_ENDPOINT"),
		Bucket:          getenv("S3_BUCKET"),
		AccessKeyID:     getenv("S3_ACCESS_KEY_ID"),
		SecretAccessKey: getenv("S3_SECRET_ACCESS_KEY"),
		Region:          getenv("S3_REGION"),
	}
	set, err := together("S3 storage", [][2]string{
		{"S3_ENDPOINT", s.Endpoint}, {"S3_BUCKET", s.Bucket},
		{"S3_ACCESS_KEY_ID", s.AccessKeyID}, {"S3_SECRET_ACCESS_KEY", s.SecretAccessKey},
	})
	if !set || err != nil {
		return S3{}, err
	}
	// Never the value itself: a user part may hold the keys.
	if _, err := Origin("S3_ENDPOINT", s.Endpoint); err != nil {
		return S3{}, errors.New("S3_ENDPOINT must be an absolute http or https URL")
	}
	if u, _ := url.Parse(s.Endpoint); (u.Path != "" && u.Path != "/") || strings.ContainsAny(s.Endpoint, "?#") || u.User != nil {
		return S3{}, errors.New("S3_ENDPOINT must have no path, query, fragment or user")
	}
	s.Endpoint = strings.TrimSuffix(s.Endpoint, "/")
	return s, nil
}

// together checks that the variables (name, value) of one feature are all
// set or all empty, and reports which. Its error names the missing
// variables, never a value.
func together(feature string, vars [][2]string) (bool, error) {
	var names, missing []string
	for _, v := range vars {
		names = append(names, v[0])
		if v[1] == "" {
			missing = append(missing, v[0])
		}
	}
	switch len(missing) {
	case len(vars):
		return false, nil
	case 0:
		return true, nil
	}
	verb := "is"
	if len(missing) > 1 {
		verb = "are"
	}
	all := strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	return false, fmt.Errorf("%s %s not set; %s needs %s together", strings.Join(missing, " and "), verb, feature, all)
}

// Origin returns the scheme://host:port of an absolute http(s) URL, with the
// default port filled in, so URLs that name the same origin compare equal.
func Origin(name, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("%s must be an absolute http or https URL, got %q", name, raw)
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port, nil
}

func parsePort(getenv func(string) string, name string, def int) (int, error) {
	v := getenv(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be a number, got %q", name, v)
	}
	if n < 1 || n > 65535 {
		return 0, fmt.Errorf("%s must be between 1 and 65535, got %d", name, n)
	}
	return n, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
