package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// maxDeploySizeBytesDefault limits the request body (the tar.gz) of the /deploy route
	maxDeploySizeBytesDefault int64 = 20 << 20 // 20 MiB

	// maxNumOfTarEntriesDefault limits the total number of entries in the tar.gz
	maxNumOfTarEntriesDefault = 2_500

	// maxSingleFileSizeBytesDefault limits each single entry once unpacked
	maxSingleFileSizeBytesDefault int64 = 5 << 20 // 5 MiB
)

var config *Config

type RouteConfig struct {
	Owner string `yaml:"owner"`
	Repo  string `yaml:"repo"`
}

type LimitConfig struct {
	MaxDeploymentSizeRaw   string `yaml:"max_deployment_size"`
	maxDeploymentSizeBytes int64
	MaxNumberOfTarEntries  int    `yaml:"max_number_of_tar_entries"`
	MaxSingleFileSizeRaw   string `yaml:"max_single_file_size"`
	maxSingleFileSizeBytes int64
}

func (lc *LimitConfig) checkAndSetDefaults() error {
	if lc.MaxDeploymentSizeRaw != "" {
		parsed, err := parseSize(lc.MaxDeploymentSizeRaw)
		if err != nil {
			return errors.New("max_deployment_size could not be parsed")
		}
		lc.maxDeploymentSizeBytes = parsed
	} else { // if not set
		lc.maxDeploymentSizeBytes = maxDeploySizeBytesDefault
	}

	if lc.MaxNumberOfTarEntries == 0 {
		lc.MaxNumberOfTarEntries = maxNumOfTarEntriesDefault
	}
	if lc.MaxNumberOfTarEntries < 1 {
		return errors.New("c.Limits.MaxNumberOfTarEntries must be greater than 0")
	}

	if lc.MaxSingleFileSizeRaw != "" {
		parsed, err := parseSize(lc.MaxSingleFileSizeRaw)
		if err != nil {
			return errors.New("max_single_file_size could not be parsed")
		}
		lc.maxSingleFileSizeBytes = parsed
	} else { // if not set
		lc.maxSingleFileSizeBytes = maxSingleFileSizeBytesDefault
	}
	return nil
}

type OAuthConfig struct {
	ID       string
	Secret   string
	AuthURL  string `yaml:"auth_url"`
	TokenURL string `yaml:"token_url"`
}

type Config struct {
	ForgeURL         string                  `yaml:"forge_url"`
	PagesURL         string                  `yaml:"pages_url"`
	ServePath        string                  `yaml:"serve_path"`
	OAuth            OAuthConfig             `yaml:"oauth"`
	Routes           map[string]RouteConfig  `yaml:"routes"`
	Limits           LimitConfig             `yaml:"limits"`
	LimitsPerProject map[string]*LimitConfig `yaml:"limits_per_project"`
}

func (c *Config) checkAndSetDefaults() error {
	if c.ForgeURL == "" {
		return errors.New("forge_url required")
	}
	if c.PagesURL == "" {
		return errors.New("pages_url required")
	}
	if c.ServePath == "" {
		c.ServePath = "/srv"
	}
	if c.OAuth.ID == "" {
		return errors.New("oidc.id is required")
	}
	if c.OAuth.Secret == "" {
		return errors.New("oidc.secret is required")
	}
	if c.OAuth.AuthURL == "" {
		return errors.New("oidc.auth_url is required")
	}
	if c.OAuth.TokenURL == "" {
		return errors.New("oidc.token_url is required")
	}

	// check limits
	if err := c.Limits.checkAndSetDefaults(); err != nil {
		return err
	}

	// check limits_per_projects and normalize keys to lowercase so that they
	// match the lowercased owner/repo lookup keys used by the Get*ForDeployment
	// helpers (NewForgePage lowercases owner and repo by default).
	if c.LimitsPerProject != nil {
		normalized := make(map[string]*LimitConfig, len(c.LimitsPerProject))
		for key, limitsConfig := range c.LimitsPerProject {
			if err := limitsConfig.checkAndSetDefaults(); err != nil {
				return err
			}
			normalizedKey := strings.ToLower(key)
			if _, dup := normalized[normalizedKey]; dup {
				return fmt.Errorf("duplicate limits_per_project key after lowercasing: %q", normalizedKey)
			}
			normalized[normalizedKey] = limitsConfig
		}
		c.LimitsPerProject = normalized
	}

	return nil
}

func LoadConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return err
	}
	if err := c.checkAndSetDefaults(); err != nil {
		return err
	}
	config = &c
	return nil
}

func (c *Config) GetPagesURLHostOnly() string {
	return strings.ReplaceAll(strings.ReplaceAll(c.PagesURL, "https://", ""), "http://", "")
}

func (c *Config) GetPagesURLHostOnlyWithoutPort() string {
	host := c.GetPagesURLHostOnly()
	if strings.Contains(host, ":") {
		return strings.Split(host, ":")[0]
	} else {
		return host
	}
}

func (c *Config) GetPagesURLWithAdditionalSubdomain(subdomain string) string {
	return InsertStringAfterSubstring(c.PagesURL, `^(https?://)`, subdomain+".")
}

// GetMaxDeploymentSizeForDeployment returns either the specfic setting for this
// deployment (limits_per_project.[project].max_deployment_size) if set, or the
// global default
func (c *Config) GetMaxDeploymentSizeForDeployment(fp *ForgePage) int64 {
	if c.LimitsPerProject == nil {
		return c.Limits.maxDeploymentSizeBytes // global default
	}
	if specifiedLimits, ok := c.LimitsPerProject[fmt.Sprintf("%s/%s", fp.Owner, fp.Repo)]; ok {
		return specifiedLimits.maxDeploymentSizeBytes
	} else { // deployment slug not existent in config
		return c.Limits.maxDeploymentSizeBytes // global default
	}
}

// GetLimitReaderForDeployment wraps r into an io.LimitReader in order to ensure correct
// request body limits aside from just reading the Content-Length header. This may break
// gzip.Reader and tar.Reader, but this is fine since that means that the user submitted a
// wront Content-Length header in the first place.
func (c *Config) GetLimitReaderForDeployment(fp *ForgePage, r io.Reader) io.Reader {
	n := c.GetMaxDeploymentSizeForDeployment(fp)
	return io.LimitReader(r, n)
}

// GetNumOfTarEntriesForDeployment returns either the specfic setting for this
// deployment (limits_per_project.[project].max_number_of_tar_entries)
func (c *Config) GetNumOfTarEntriesForDeployment(fp *ForgePage) int {
	if c.LimitsPerProject == nil {
		return c.Limits.MaxNumberOfTarEntries // global default
	}
	if specifiedLimits, ok := c.LimitsPerProject[fmt.Sprintf("%s/%s", fp.Owner, fp.Repo)]; ok {
		return specifiedLimits.MaxNumberOfTarEntries
	} else { // deployment slug not existent in config
		return c.Limits.MaxNumberOfTarEntries // global default
	}
}

func (c *Config) GetMaxSingleFileSizeBytesForDeployment(fp *ForgePage) int64 {
	if c.LimitsPerProject == nil {
		return c.Limits.maxSingleFileSizeBytes // global default
	}
	if specifiedLimits, ok := c.LimitsPerProject[fmt.Sprintf("%s/%s", fp.Owner, fp.Repo)]; ok {
		return specifiedLimits.maxSingleFileSizeBytes
	} else { // deployment slug not existent in config
		return c.Limits.maxSingleFileSizeBytes // global default
	}
}
