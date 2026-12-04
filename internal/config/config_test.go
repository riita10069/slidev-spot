package config

import (
	"slices"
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

func TestLoadS3(t *testing.T) {
	const key, secret = "AKIAEXAMPLEKEYID", "wJalrXUtnFEMI-example-secret"
	all := map[string]string{
		"S3_ENDPOINT": "http://127.0.0.1:9000", "S3_BUCKET": "slidev-spot",
		"S3_ACCESS_KEY_ID": key, "S3_SECRET_ACCESS_KEY": secret,
	}
	with := func(changes map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range all {
			m[k] = v
		}
		for k, v := range changes {
			if v == "" {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}
	const needs = "S3 storage needs S3_ENDPOINT, S3_BUCKET, S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY together"
	tests := []struct {
		name    string
		env     map[string]string
		want    S3
		wantErr string
	}{
		{name: "none", env: map[string]string{}},
		{name: "a region alone keeps the volume", env: map[string]string{"S3_REGION": "eu-west-1"}},
		{
			name: "all set",
			env:  all,
			want: S3{Endpoint: "http://127.0.0.1:9000", Bucket: "slidev-spot", AccessKeyID: key, SecretAccessKey: secret},
		},
		{
			name: "all set with a region and a trailing slash",
			env:  with(map[string]string{"S3_ENDPOINT": "https://s3.eu-west-1.amazonaws.com/", "S3_REGION": "eu-west-1"}),
			want: S3{Endpoint: "https://s3.eu-west-1.amazonaws.com", Bucket: "slidev-spot", AccessKeyID: key, SecretAccessKey: secret, Region: "eu-west-1"},
		},
		{name: "no endpoint", env: with(map[string]string{"S3_ENDPOINT": ""}), wantErr: "S3_ENDPOINT is not set; " + needs},
		{name: "no bucket", env: with(map[string]string{"S3_BUCKET": ""}), wantErr: "S3_BUCKET is not set; " + needs},
		{name: "no access key", env: with(map[string]string{"S3_ACCESS_KEY_ID": ""}), wantErr: "S3_ACCESS_KEY_ID is not set; " + needs},
		{name: "no secret", env: with(map[string]string{"S3_SECRET_ACCESS_KEY": ""}), wantErr: "S3_SECRET_ACCESS_KEY is not set; " + needs},
		{
			name:    "no bucket and no secret",
			env:     with(map[string]string{"S3_BUCKET": "", "S3_SECRET_ACCESS_KEY": ""}),
			wantErr: "S3_BUCKET and S3_SECRET_ACCESS_KEY are not set; " + needs,
		},
		{
			name:    "only the keys",
			env:     map[string]string{"S3_ACCESS_KEY_ID": key, "S3_SECRET_ACCESS_KEY": secret},
			wantErr: "S3_ENDPOINT and S3_BUCKET are not set; " + needs,
		},
		{
			name:    "only the endpoint",
			env:     map[string]string{"S3_ENDPOINT": "http://127.0.0.1:9000"},
			wantErr: "S3_BUCKET and S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY are not set; " + needs,
		},
		{name: "relative endpoint", env: with(map[string]string{"S3_ENDPOINT": "127.0.0.1:9000"}), wantErr: "S3_ENDPOINT must be an absolute http or https URL"},
		{name: "endpoint with another scheme", env: with(map[string]string{"S3_ENDPOINT": "ftp://s3.example.com"}), wantErr: "S3_ENDPOINT must be an absolute http or https URL"},
		{name: "endpoint with a path", env: with(map[string]string{"S3_ENDPOINT": "https://s3.example.com/bucket"}), wantErr: "S3_ENDPOINT must have no path, query, fragment or user"},
		{name: "endpoint with a query", env: with(map[string]string{"S3_ENDPOINT": "https://s3.example.com?x=1"}), wantErr: "S3_ENDPOINT must have no path, query, fragment or user"},
		{
			name:    "endpoint with the keys and another scheme",
			env:     with(map[string]string{"S3_ENDPOINT": "ftp://" + key + ":" + secret + "@s3.example.com"}),
			wantErr: "S3_ENDPOINT must be an absolute http or https URL",
		},
		{
			name:    "endpoint with the keys and no host",
			env:     with(map[string]string{"S3_ENDPOINT": "http://" + key + ":" + secret + "@"}),
			wantErr: "S3_ENDPOINT must be an absolute http or https URL",
		},
		{
			name:    "endpoint with the keys and a bad port",
			env:     with(map[string]string{"S3_ENDPOINT": "http://" + key + ":" + secret + "@s3.example.com:x"}),
			wantErr: "S3_ENDPOINT must be an absolute http or https URL",
		},
		{
			name:    "endpoint with the keys as a user",
			env:     with(map[string]string{"S3_ENDPOINT": "https://" + key + ":" + secret + "@s3.example.com"}),
			wantErr: "S3_ENDPOINT must have no path, query, fragment or user",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(env(tt.env))
			if err != nil && (strings.Contains(err.Error(), key) || strings.Contains(err.Error(), secret)) {
				t.Fatalf("Load() error %q contains the access key or the secret", err)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got.S3 != tt.want || got.S3.Enabled() != (tt.want.Endpoint != "") {
				t.Fatalf("Load().S3 = %+v (enabled %v), want %+v", got.S3, got.S3.Enabled(), tt.want)
			}
		})
	}
}

func TestDatabase(t *testing.T) {
	const pw = "db-Secret-pw"
	for _, tt := range []struct {
		name, url, wantErr string
	}{
		{name: "unset keeps SQLite"},
		{name: "postgres", url: "postgres://spot:" + pw + "@127.0.0.1:5432/spot?sslmode=disable"},
		{name: "postgresql", url: "postgresql://spot@db.example.com/spot"},
		{name: "socket in the query", url: "postgres:///spot?host=/run/postgresql"},
		{name: "another scheme", url: "mysql://spot:" + pw + "@127.0.0.1/spot", wantErr: "DATABASE_URL must be"},
		{name: "key=value pairs", url: "host=127.0.0.1 password=" + pw, wantErr: "DATABASE_URL must be"},
		{name: "no slashes", url: "postgres:" + pw, wantErr: "DATABASE_URL must be"},
		{name: "unparsable", url: "postgres://spot:" + pw + "@127.0.0.1:x/spot", wantErr: "DATABASE_URL must be"},
		{name: "bad escape", url: "postgres://spot:" + pw + "%zz@127.0.0.1/spot", wantErr: "DATABASE_URL must be"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			vars := map[string]string{"DATABASE_URL": tt.url}
			got, err := Database(env(vars))
			_, loadErr := Load(env(vars))
			for _, e := range []error{err, loadErr} {
				if e != nil && strings.Contains(e.Error(), pw) {
					t.Fatalf("error %q contains the password", e)
				}
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || loadErr == nil || loadErr.Error() != err.Error() {
					t.Fatalf("Database() = %v, Load() = %v; want %q from both", err, loadErr, tt.wantErr)
				}
				return
			}
			if err != nil || loadErr != nil {
				t.Fatalf("Database() = %v, Load() = %v", err, loadErr)
			}
			if got.URL != tt.url || got.Postgres() != (tt.url != "") {
				t.Fatalf("Database() = %+v (postgres %v)", got, got.Postgres())
			}
		})
	}
	// Like DataDir, it reads nothing else.
	broken := map[string]string{"PORT": "nope", "DATABASE_URL": "postgres://h/db"}
	if got, err := Database(env(broken)); err != nil || got.URL != "postgres://h/db" {
		t.Errorf("Database() = %+v, %v beside a bad PORT", got, err)
	}
}

func TestDBRedactedAndSecrets(t *testing.T) {
	for _, tt := range []struct {
		url, redacted string
		secrets       []string
	}{
		{"", "", nil},
		{"postgres://127.0.0.1:5432/spot", "postgres://127.0.0.1:5432/spot", nil},
		{"postgres://spot@db/spot", "postgres://spot@db/spot", nil},
		{"postgres://spot:pw-one@127.0.0.1:5432/spot?sslmode=disable", "postgres://spot:xxxxx@127.0.0.1:5432/spot", []string{"pw-one"}},
		{"postgresql://spot:p%40ss%2Fw@db.example.com/spot#x", "postgresql://spot:xxxxx@db.example.com/spot", []string{"p@ss/w", "p%40ss%2Fw"}},
		{"postgres://spot@db/spot?password=pw-two&sslmode=require", "postgres://spot@db/spot", []string{"pw-two"}},
		{"postgres://u:a@b@db?password=a%26b", "postgres://u:xxxxx@db", []string{"a@b", "a&b"}},
	} {
		d := DB{URL: tt.url}
		got := d.Redacted()
		if got != tt.redacted {
			t.Errorf("Redacted(%q) = %q, want %q", tt.url, got, tt.redacted)
		}
		for _, s := range tt.secrets {
			if strings.Contains(got, s) {
				t.Errorf("Redacted(%q) = %q has the password", tt.url, got)
			}
		}
		if secrets := d.Secrets(); !slices.Equal(secrets, tt.secrets) {
			t.Errorf("Secrets(%q) = %q, want %q", tt.url, secrets, tt.secrets)
		}
	}
}
