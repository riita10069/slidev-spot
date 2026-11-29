package appserver

import "testing"

func TestPickLang(t *testing.T) {
	tests := []struct{ header, want string }{
		{"ja", "ja"},
		{"ja-JP,ja;q=0.9,en;q=0.8", "ja"},
		{"ja-JP", "ja"},
		{"JA-jp", "ja"},
		{"en", "en"},
		{"en-US", "en"},
		{"en-US,en;q=0.9,ja;q=0.8", "en"},
		{"fr", "en"},
		{"fr,ja;q=0.5", "ja"},
		{"fr, ja;q=0.5, en;q=0.4", "ja"},
		{"", "en"},
		{"ja;q=0", "en"},
		{"ja;q=0.0, en;q=0", "en"},
		{"*", "en"},
		{"en;q=0, *", "ja"},
		{"*;q=0.5, ja", "ja"},
		{"ja, en", "ja"},
		{"en, ja", "en"},
		{"en;q=0.5, ja;q=0.5", "en"},
		{"ja;q=0.5, en;q=0.5", "ja"},
		{"en;q=0.3, ja-JP;q=0.2, ja;q=0.9", "ja"},
		{" ja ; q = 0.7 , en ; q=0.6", "ja"},
		{"ja;Q=0.9,en;q=0.8", "ja"},
		{"ja;q=2, en;q=0.1", "en"},
		{"ja;q=abc", "en"},
		{"ja;q=NaN", "en"},
		{"ja;q=-1", "en"},
		{"ja_JP", "en"},
		{"j@", "en"},
		{"verylongtag", "en"},
		{",,,;;;", "en"},
		{"ja-", "en"},
		{"1ja", "en"},
	}
	for _, tt := range tests {
		t.Run(tt.header, func(t *testing.T) {
			if got := pickLang(tt.header); got != tt.want {
				t.Errorf("pickLang(%q) = %q, want %q", tt.header, got, tt.want)
			}
		})
	}
}
