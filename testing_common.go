package main

import (
	"os"
	"testing"
)

func SetDefaultTestConfig(t *testing.T) {
	config = &Config{
		ForgeURL: "https://forgejo.example.com",
		PagesURL: "https://pages.example.com",
		OAuth: OAuthConfig{
			ID:       "bla",
			Secret:   "another-bla",
			AuthURL:  "https://forgejo.example.com/auth",
			TokenURL: "https://forgejo.example.com/token",
		},
		ServePath: os.TempDir(),
	}
	if err := config.checkAndSetDefaults(); err != nil {
		t.Fatalf("error verifying default test config: %v", err)
	}
}
