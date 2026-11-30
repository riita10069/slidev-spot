// Package config reads the server settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net/url"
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
}

// OIDC names the OpenID Connect provider and this app's client at it. All
// three fields are set, or all are empty and SSO is off.
type OIDC struct {
	Issuer       string // OIDC_ISSUER, without a trailing slash
	ClientID     string // OIDC_CLIENT_ID
	ClientSecret string // OIDC_CLIENT_SECRET
}

// Enabled reports whether SSO is configured.
func (o OIDC) Enabled() bool { return o.Issuer != "" }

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
	var missing []string
	for _, v := range []struct{ name, value string }{
		{"OIDC_ISSUER", o.Issuer}, {"OIDC_CLIENT_ID", o.ClientID}, {"OIDC_CLIENT_SECRET", o.ClientSecret},
	} {
		if v.value == "" {
			missing = append(missing, v.name)
		}
	}
	switch len(missing) {
	case 3:
		return OIDC{}, nil
	case 0:
	default:
		verb := "is"
		if len(missing) > 1 {
			verb = "are"
		}
		return OIDC{}, fmt.Errorf("%s %s not set; OIDC needs OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET together",
			strings.Join(missing, " and "), verb)
	}
	o.Issuer = strings.TrimRight(o.Issuer, "/")
	if _, err := Origin("OIDC_ISSUER", o.Issuer); err != nil {
		return OIDC{}, err
	}
	return o, nil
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
