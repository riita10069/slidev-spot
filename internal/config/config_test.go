package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults",
			env:  map[string]string{},
			want: Config{
				Port: 3000, DecksPort: 3001, DataDir: "./data",
				PublicURL: "http://localhost:3000", DecksURL: "http://localhost:3001",
			},
		},
		{
			name: "default URLs follow the ports",
			env:  map[string]string{"PORT": "8080", "DECKS_PORT": "8081"},
			want: Config{
				Port: 8080, DecksPort: 8081, DataDir: "./data",
				PublicURL: "http://localhost:8080", DecksURL: "http://localhost:8081",
			},
		},
		{
			name: "all set",
			env: map[string]string{
				"PORT": "3000", "DECKS_PORT": "3001", "DATA_DIR": "/tmp/x",
				"PUBLIC_URL": "http://127.0.0.1:3000", "DECKS_URL": "http://127.0.0.1:3001",
			},
			want: Config{
				Port: 3000, DecksPort: 3001, DataDir: "/tmp/x",
				PublicURL: "http://127.0.0.1:3000", DecksURL: "http://127.0.0.1:3001",
			},
		},
		{
			name: "port bounds are accepted",
			env:  map[string]string{"PORT": "1", "DECKS_PORT": "65535"},
			want: Config{
				Port: 1, DecksPort: 65535, DataDir: "./data",
				PublicURL: "http://localhost:1", DecksURL: "http://localhost:65535",
			},
		},
		{name: "non-numeric PORT", env: map[string]string{"PORT": "abc"}, wantErr: "PORT must be a number"},
		{name: "non-numeric DECKS_PORT", env: map[string]string{"DECKS_PORT": "30a1"}, wantErr: "DECKS_PORT must be a number"},
		{name: "PORT zero", env: map[string]string{"PORT": "0"}, wantErr: "PORT must be between 1 and 65535"},
		{name: "PORT negative", env: map[string]string{"PORT": "-1"}, wantErr: "PORT must be between 1 and 65535"},
		{name: "DECKS_PORT too large", env: map[string]string{"DECKS_PORT": "65536"}, wantErr: "DECKS_PORT must be between 1 and 65535"},
		{name: "same ports", env: map[string]string{"PORT": "4000", "DECKS_PORT": "4000"}, wantErr: "must differ"},
		{name: "PORT equals default DECKS_PORT", env: map[string]string{"PORT": "3001"}, wantErr: "must differ"},
		{
			name: "decks behind a proxy on their own hostname",
			env:  map[string]string{"PUBLIC_URL": "https://spot.example.com", "DECKS_URL": "https://decks.example-usercontent.com"},
			want: Config{
				Port: 3000, DecksPort: 3001, DataDir: "./data",
				PublicURL: "https://spot.example.com", DecksURL: "https://decks.example-usercontent.com",
			},
		},
		{
			name:    "same origin for app and decks",
			env:     map[string]string{"PUBLIC_URL": "https://spot.example.com", "DECKS_URL": "https://spot.example.com/decks"},
			wantErr: "must be different origins",
		},
		{
			name:    "same origin through the default port and case",
			env:     map[string]string{"PUBLIC_URL": "http://Spot.example.com", "DECKS_URL": "http://spot.example.com:80"},
			wantErr: "must be different origins",
		},
		{
			name:    "DECKS_URL with a path",
			env:     map[string]string{"PUBLIC_URL": "https://spot.example.com", "DECKS_URL": "https://decks.example.com/decks"},
			wantErr: "DECKS_URL must have no path",
		},
		{name: "DECKS_URL with a query", env: map[string]string{"DECKS_URL": "https://decks.example.com?x=1"}, wantErr: "DECKS_URL must have no path"},
		{name: "DECKS_URL with a fragment", env: map[string]string{"DECKS_URL": "https://decks.example.com/#x"}, wantErr: "DECKS_URL must have no path"},
		{name: "DECKS_URL with a user", env: map[string]string{"DECKS_URL": "https://u@decks.example.com"}, wantErr: "DECKS_URL must have no path"},
		{name: "DECKS_URL with an empty fragment", env: map[string]string{"DECKS_URL": "https://decks.example.com/#"}, wantErr: "DECKS_URL must have no path"},
		{name: "DECKS_URL with an empty query", env: map[string]string{"DECKS_URL": "https://decks.example.com/?"}, wantErr: "DECKS_URL must have no path"},
		{name: "DECKS_URL with a password", env: map[string]string{"DECKS_URL": "https://u:hunter2-secret@decks.example.com"}, wantErr: "DECKS_URL must have no path"},
		{
			name: "DECKS_URL with a trailing slash",
			env:  map[string]string{"PUBLIC_URL": "https://spot.example.com", "DECKS_URL": "https://decks.example.com/"},
			want: Config{
				Port: 3000, DecksPort: 3001, DataDir: "./data",
				PublicURL: "https://spot.example.com", DecksURL: "https://decks.example.com/",
			},
		},
		{name: "relative PUBLIC_URL", env: map[string]string{"PUBLIC_URL": "spot.example.com"}, wantErr: "PUBLIC_URL must be an absolute http or https URL"},
		{name: "DECKS_URL with another scheme", env: map[string]string{"DECKS_URL": "ftp://decks.example.com"}, wantErr: "DECKS_URL must be an absolute http or https URL"},
		{
			name: "OIDC on, trailing slash stripped",
			env: map[string]string{
				"OIDC_ISSUER": "https://idp.example.com/realms/corp/", "OIDC_CLIENT_ID": "slidev-spot", "OIDC_CLIENT_SECRET": "s3cret",
			},
			want: Config{
				Port: 3000, DecksPort: 3001, DataDir: "./data",
				PublicURL: "http://localhost:3000", DecksURL: "http://localhost:3001",
				OIDC: OIDC{Issuer: "https://idp.example.com/realms/corp", ClientID: "slidev-spot", ClientSecret: "s3cret"},
			},
		},
		{
			name:    "OIDC without the secret",
			env:     map[string]string{"OIDC_ISSUER": "https://idp.example.com", "OIDC_CLIENT_ID": "slidev-spot"},
			wantErr: "OIDC_CLIENT_SECRET is not set; OIDC needs OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET together",
		},
		{
			name:    "OIDC with only the secret",
			env:     map[string]string{"OIDC_CLIENT_SECRET": "s3cret"},
			wantErr: "OIDC_ISSUER and OIDC_CLIENT_ID are not set; OIDC needs",
		},
		{
			name:    "OIDC issuer not absolute",
			env:     map[string]string{"OIDC_ISSUER": "idp.example.com", "OIDC_CLIENT_ID": "slidev-spot", "OIDC_CLIENT_SECRET": "s3cret"},
			wantErr: "OIDC_ISSUER must be an absolute http or https URL",
		},
		{
			name:    "OIDC issuer with another scheme",
			env:     map[string]string{"OIDC_ISSUER": "ftp://idp.example.com", "OIDC_CLIENT_ID": "slidev-spot", "OIDC_CLIENT_SECRET": "s3cret"},
			wantErr: "OIDC_ISSUER must be an absolute http or https URL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(env(tt.env))
			if tt.wantErr != "" {
				if err != nil && tt.env["OIDC_CLIENT_SECRET"] != "" && strings.Contains(err.Error(), tt.env["OIDC_CLIENT_SECRET"]) {
					t.Fatalf("Load() error %q contains the client secret", err)
				}
				if err != nil && strings.Contains(err.Error(), "hunter2-secret") {
					t.Fatalf("Load() error %q contains the DECKS_URL password", err)
				}
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got.OIDC.Enabled() != (tt.want.OIDC.Issuer != "") {
				t.Fatalf("OIDC.Enabled() = %v for %+v", got.OIDC.Enabled(), got.OIDC)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// DataDir works where Load fails: the token command reads only DATA_DIR.
func TestDataDir(t *testing.T) {
	broken := map[string]string{"PORT": "nope", "OIDC_ISSUER": "http://idp"}
	if _, err := Load(env(broken)); err == nil {
		t.Fatal("Load accepted a bad PORT and a partial OIDC")
	}
	if got := DataDir(env(broken)); got != "./data" {
		t.Errorf("DataDir without DATA_DIR = %q, want ./data", got)
	}
	broken["DATA_DIR"] = "/var/lib/slidev-spot"
	if got := DataDir(env(broken)); got != "/var/lib/slidev-spot" {
		t.Errorf("DataDir = %q, want /var/lib/slidev-spot", got)
	}
}
