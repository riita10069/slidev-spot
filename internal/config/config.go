// Package config reads the server settings from the environment.
package config

import (
	"fmt"
	"strconv"
)

// Config is the server configuration.
type Config struct {
	Port      int    // app origin port (PORT)
	DecksPort int    // decks origin port (DECKS_PORT)
	DataDir   string // directory for the SQLite file and deck files (DATA_DIR)
	PublicURL string // external URL of the app origin (PUBLIC_URL)
	DecksURL  string // external URL of the decks origin (DECKS_URL)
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
	return Config{
		Port:      port,
		DecksPort: decksPort,
		DataDir:   orDefault(getenv("DATA_DIR"), "./data"),
		PublicURL: orDefault(getenv("PUBLIC_URL"), fmt.Sprintf("http://localhost:%d", port)),
		DecksURL:  orDefault(getenv("DECKS_URL"), fmt.Sprintf("http://localhost:%d", decksPort)),
	}, nil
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
