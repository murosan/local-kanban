package main

import (
	"flag"
	"slices"
	"testing"
)

func TestIsAllowedOrigin(t *testing.T) {
	t.Run("default localhost origins", func(t *testing.T) {
		t.Setenv("CORS_ALLOWED_ORIGINS", "")

		allowed := []string{
			"",
			"http://localhost:3737",
			"https://localhost:5173",
			"http://127.0.0.1:3737",
			"http://[::1]:3737",
		}
		for _, origin := range allowed {
			if !isAllowedOrigin(nil, origin) {
				t.Errorf("expected origin %q to be allowed", origin)
			}
		}

		denied := []string{
			"http://frontend:5173",
			"https://evil.example.com",
			"http://localhost.evil.com",
			"http://evil@localhost:3737",
			"http://localhost:3737/",
			"http://localhost:3737/path",
			"http://localhost:3737?",
			"http://localhost:3737?q=1",
			"http://localhost:3737#",
			"http://localhost:3737#frag",
			"http://localhost:",
			"javascript:alert(1)",
			"file:///etc/passwd",
			"null",
		}
		for _, origin := range denied {
			if isAllowedOrigin(nil, origin) {
				t.Errorf("expected origin %q to be denied", origin)
			}
		}
	})

	t.Run("CORS_ALLOWED_ORIGINS override", func(t *testing.T) {
		t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.example.com/, http://192.168.1.10:3737")

		if !isAllowedOrigin(nil, "https://APP.example.com") {
			t.Errorf("expected case-insensitive match (ignoring trailing slash) to be allowed")
		}
		if !isAllowedOrigin(nil, "http://192.168.1.10:3737") {
			t.Errorf("expected second configured origin to be allowed")
		}
		if isAllowedOrigin(nil, "http://localhost:3737") {
			t.Errorf("expected default localhost origin to be denied when env override is set")
		}
		if isAllowedOrigin(nil, "https://app.example.com/") {
			t.Errorf("expected incoming origin with trailing slash to be denied")
		}
	})

	t.Run("CORS_ALLOWED_ORIGINS wildcard", func(t *testing.T) {
		t.Setenv("CORS_ALLOWED_ORIGINS", "*")
		if !isAllowedOrigin(nil, "https://any.example.com") {
			t.Errorf("expected wildcard to allow any origin")
		}
	})
}

func TestSplitAddArgs(t *testing.T) {
	newFS := func() *flag.FlagSet {
		fs := flag.NewFlagSet("add", flag.ContinueOnError)
		fs.String("status", "col-todo", "")
		fs.String("tags", "", "")
		fs.String("desc", "", "")
		fs.String("cards-dir", "./cards", "")
		return fs
	}

	tests := []struct {
		name      string
		args      []string
		wantTitle []string
		wantFlags []string
	}{
		{
			name:      "flags after title",
			args:      []string{"Fix", "bug", "--status", "col-in-progress", "--tags=a,b"},
			wantTitle: []string{"Fix", "bug"},
			wantFlags: []string{"--status", "col-in-progress", "--tags=a,b"},
		},
		{
			name:      "flags before title",
			args:      []string{"-status", "col-done", "Ship release"},
			wantTitle: []string{"Ship release"},
			wantFlags: []string{"-status", "col-done"},
		},
		{
			name:      "double-dash terminates flags",
			args:      []string{"--tags", "cli", "--", "--literal-title", "-x"},
			wantTitle: []string{"--literal-title", "-x"},
			wantFlags: []string{"--tags", "cli"},
		},
		{
			name:      "triple-dash flag does not consume next token",
			args:      []string{"---status", "Title"},
			wantTitle: []string{"Title"},
			wantFlags: []string{"---status"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotTitle, gotFlags := splitAddArgs(tc.args, newFS())
			if !slices.Equal(gotTitle, tc.wantTitle) {
				t.Errorf("titleParts = %v, want %v", gotTitle, tc.wantTitle)
			}
			if !slices.Equal(gotFlags, tc.wantFlags) {
				t.Errorf("flagArgs = %v, want %v", gotFlags, tc.wantFlags)
			}
		})
	}
}
