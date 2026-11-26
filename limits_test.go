package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestParseSize(t *testing.T) {
	good := map[string]int64{
		"20971520": 20971520, "1": 1, "1K": 1 << 10, "20M": 20 << 20, "10G": 10 << 30, "1T": 1 << 40,
		"10g": 10 << 30, " 5 MB ": 5 << 20, "10GiB": 10 << 30, "512KiB": 512 << 10, "7b": 7,
	}
	for in, want := range good {
		got, err := parseSize(in)
		if err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", " ", "G", "abc", "-1", "0", "0G", "1.5G", "10X", "99999999999T", "9223372036854775808"} {
		if got, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) = %d, want an error", in, got)
		}
	}
}

func TestLimitConfig_CheckAndSetDefaults(t *testing.T) {
	fp := &ForgePage{Owner: "owner", Repo: "repo"}

	// empty config -> defaults applied
	lc := LimitConfig{}
	if err := lc.checkAndSetDefaults(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if lc.MaxNumberOfTarEntries != maxNumOfTarEntriesDefault {
		t.Errorf("MaxNumberOfTarEntries = %d, want default %d", lc.MaxNumberOfTarEntries, maxNumOfTarEntriesDefault)
	}
	c := &Config{Limits: lc}
	if got := c.GetMaxDeploymentSizeForDeployment(fp); got != maxDeploySizeBytesDefault {
		t.Errorf("maxDeploymentSizeBytes = %d, want default %d", got, maxDeploySizeBytesDefault)
	}
	if got := c.GetMaxSingleFileSizeBytesForDeployment(fp); got != maxSingleFileSizeBytesDefault {
		t.Errorf("maxSingleFileSizeBytes = %d, want default %d", got, maxSingleFileSizeBytesDefault)
	}

	// explicit values are parsed and retained
	lc = LimitConfig{MaxDeploymentSizeRaw: "10M", MaxNumberOfTarEntries: 100, MaxSingleFileSizeRaw: "1M"}
	if err := lc.checkAndSetDefaults(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c.Limits = lc
	if got := c.GetMaxDeploymentSizeForDeployment(fp); got != 10<<20 {
		t.Errorf("maxDeploymentSizeBytes = %d, want %d", got, 10<<20)
	}
	if c.GetNumOfTarEntriesForDeployment(fp) != 100 {
		t.Errorf("MaxNumberOfTarEntries = %d, want 100", c.GetNumOfTarEntriesForDeployment(fp))
	}
	if got := c.GetMaxSingleFileSizeBytesForDeployment(fp); got != 1<<20 {
		t.Errorf("maxSingleFileSizeBytes = %d, want %d", got, 1<<20)
	}

	// MaxNumberOfTarEntries == 0 -> default
	lc = LimitConfig{MaxNumberOfTarEntries: 0}
	if err := lc.checkAndSetDefaults(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if lc.MaxNumberOfTarEntries != maxNumOfTarEntriesDefault {
		t.Errorf("MaxNumberOfTarEntries = %d, want default %d", lc.MaxNumberOfTarEntries, maxNumOfTarEntriesDefault)
	}

	// invalid inputs must error
	for _, bad := range []LimitConfig{
		{MaxDeploymentSizeRaw: "abc"},
		{MaxDeploymentSizeRaw: "-1"},
		{MaxSingleFileSizeRaw: "nope"},
		{MaxNumberOfTarEntries: -1},
	} {
		if err := bad.checkAndSetDefaults(); err == nil {
			t.Errorf("expected error for %+v, got nil", bad)
		}
	}
}

func TestConfig_GetLimitsForDeployment(t *testing.T) {
	fp := &ForgePage{Owner: "owner", Repo: "repo"}
	other := &ForgePage{Owner: "other", Repo: "repo"}

	// global defaults when no per-project map is configured
	c := &Config{Limits: LimitConfig{
		maxDeploymentSizeBytes: 20 << 20,
		MaxNumberOfTarEntries:  2500,
		maxSingleFileSizeBytes: 5 << 20,
	}}
	if got := c.GetMaxDeploymentSizeForDeployment(fp); got != 20<<20 {
		t.Errorf("deployment size = %d, want %d", got, 20<<20)
	}
	if got := c.GetNumOfTarEntriesForDeployment(fp); got != 2500 {
		t.Errorf("tar entries = %d, want 2500", got)
	}
	if got := c.GetMaxSingleFileSizeBytesForDeployment(fp); got != 5<<20 {
		t.Errorf("single file size = %d, want %d", got, 5<<20)
	}

	// per-project override wins for the matching owner/repo
	c.LimitsPerProject = map[string]*LimitConfig{
		"owner/repo": {
			maxDeploymentSizeBytes: 50 << 20,
			MaxNumberOfTarEntries:  1000,
			maxSingleFileSizeBytes: 10 << 20,
		},
	}
	if got := c.GetMaxDeploymentSizeForDeployment(fp); got != 50<<20 {
		t.Errorf("deployment size = %d, want %d", got, 50<<20)
	}
	if got := c.GetNumOfTarEntriesForDeployment(fp); got != 1000 {
		t.Errorf("tar entries = %d, want 1000", got)
	}
	if got := c.GetMaxSingleFileSizeBytesForDeployment(fp); got != 10<<20 {
		t.Errorf("single file size = %d, want %d", got, 10<<20)
	}

	// non-matching key falls back to the global default
	if got := c.GetMaxDeploymentSizeForDeployment(other); got != 20<<20 {
		t.Errorf("deployment size = %d, want global default %d", got, 20<<20)
	}
	if got := c.GetNumOfTarEntriesForDeployment(other); got != 2500 {
		t.Errorf("tar entries = %d, want global default 2500", got)
	}
	if got := c.GetMaxSingleFileSizeBytesForDeployment(other); got != 5<<20 {
		t.Errorf("single file size = %d, want global default %d", got, 5<<20)
	}
}

func TestConfig_GetLimitReaderForDeployment(t *testing.T) {
	c := &Config{Limits: LimitConfig{maxDeploymentSizeBytes: 10}}
	fp := &ForgePage{Owner: "owner", Repo: "repo"}

	r := c.GetLimitReaderForDeployment(fp, bytes.NewReader(bytes.Repeat([]byte("x"), 20)))
	n, err := io.Copy(io.Discard, r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != 10 {
		t.Errorf("read %d bytes, want 10 (the configured limit)", n)
	}
}

func TestConfig_CheckAndSetDefaults_NormalizesPerProjectKeys(t *testing.T) {
	c := &Config{
		ForgeURL: "https://forge.example.com",
		PagesURL: "https://pages.example.com",
		OAuth: OAuthConfig{
			ID: "id", Secret: "secret",
			AuthURL: "https://auth.example.com", TokenURL: "https://token.example.com",
		},
		LimitsPerProject: map[string]*LimitConfig{
			"MyOrg/Repo": {MaxDeploymentSizeRaw: "50M"},
		},
	}
	if err := c.checkAndSetDefaults(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := c.LimitsPerProject["myorg/repo"]; !ok {
		t.Errorf("expected key %q after normalization, got %#v", "myorg/repo", c.LimitsPerProject)
	}
	fp := &ForgePage{Owner: "myorg", Repo: "repo"}
	if got := c.GetMaxDeploymentSizeForDeployment(fp); got != 50<<20 {
		t.Errorf("deployment size = %d, want %d (per-project override via lowercased key)", got, 50<<20)
	}
}

func TestConfig_CheckAndSetDefaults_DuplicatePerProjectKeys(t *testing.T) {
	c := &Config{
		ForgeURL: "https://forge.example.com",
		PagesURL: "https://pages.example.com",
		OAuth: OAuthConfig{
			ID: "id", Secret: "secret",
			AuthURL: "https://auth.example.com", TokenURL: "https://token.example.com",
		},
		LimitsPerProject: map[string]*LimitConfig{
			"MyOrg/Repo": {MaxDeploymentSizeRaw: "50M"},
			"myorg/repo": {MaxDeploymentSizeRaw: "10M"},
		},
	}
	err := c.checkAndSetDefaults()
	if err == nil {
		t.Fatal("expected error for duplicate keys after lowercasing, got nil")
	}
	if !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("error = %q, want it to contain %q", err.Error(), "duplicate")
	}
}
