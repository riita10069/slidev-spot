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
		{name: "relative PUBLIC_URL", env: map[string]string{"PUBLIC_URL": "spot.example.com"}, wantErr: "PUBLIC_URL must be an absolute http or https URL"},
		{name: "DECKS_URL with another scheme", env: map[string]string{"DECKS_URL": "ftp://decks.example.com"}, wantErr: "DECKS_URL must be an absolute http or https URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(env(tt.env))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
