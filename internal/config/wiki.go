package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const (
	defaultWikiTimeout = 15 * time.Second
	minWikiTimeout     = time.Second
	maxWikiTimeout     = 2 * time.Minute
)

// Wiki is [wiki] (ADR 0088).
type Wiki struct {
	Global WikiGlobal `toml:"global" json:"global"`
}

// WikiGlobal is [wiki.global]: the global wiki's server (ADR 0088, W14). The
// token is never here; it comes from WIKI_GLOBAL_TOKEN or secrets.env.
type WikiGlobal struct {
	URL      string `toml:"url" json:"url"`
	CAFile   string `toml:"ca_file" json:"ca_file"`
	CertFile string `toml:"cert_file" json:"cert_file"`
	KeyFile  string `toml:"key_file" json:"key_file"`
	Timeout  string `toml:"timeout" json:"timeout"`
	Cache    *bool  `toml:"cache" json:"cache"`
}

// Enabled is true when a server URL is set.
func (g *WikiGlobal) Enabled() bool {
	return g.URL != ""
}

// CacheOn is true unless cache is false.
func (g *WikiGlobal) CacheOn() bool {
	return g.Cache == nil || *g.Cache
}

// RequestTimeout is timeout, or 15 s when it is unset or unreadable (Check
// names a bad value).
func (g *WikiGlobal) RequestTimeout() time.Duration {
	d, err := time.ParseDuration(g.Timeout)
	if err != nil || g.Timeout == "" {
		return defaultWikiTimeout
	}
	return d
}

// Path is file as an absolute path: relative names are under configDir.
func (*WikiGlobal) Path(configDir, file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	return filepath.Join(configDir, file)
}

// Check returns an ErrInvalid naming the first bad key of [wiki.global], or
// nil. It runs when a wiki command needs the global wiki, not on every load.
func (g *WikiGlobal) Check(configDir string) error {
	if !g.Enabled() {
		return nil
	}
	if err := checkWikiURL(g.URL); err != nil {
		return err
	}
	if (g.CertFile == "") != (g.KeyFile == "") {
		return fmt.Errorf("%w: wiki.global.cert_file and wiki.global.key_file go together", ErrInvalid)
	}
	if err := checkWikiTimeout(g.Timeout); err != nil {
		return err
	}
	return checkWikiFiles(g, configDir)
}

// checkWikiURL requires https, or http to a loopback host (tests only).
func checkWikiURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%w: wiki.global.url %q is not a URL", ErrInvalid, raw)
	}
	if u.Scheme == "https" || (u.Scheme == "http" && loopbackHost(u.Hostname())) {
		return nil
	}
	return fmt.Errorf("%w: wiki.global.url must be https, or http to a loopback host", ErrInvalid)
}

// loopbackHost is true for localhost and loopback IP addresses.
func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkWikiTimeout requires a timeout from 1 s to 2 m, when one is set.
func checkWikiTimeout(raw string) error {
	if raw == "" {
		return nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < minWikiTimeout || d > maxWikiTimeout {
		return fmt.Errorf("%w: wiki.global.timeout must be from 1s to 2m, not %q", ErrInvalid, raw)
	}
	return nil
}

// checkWikiFiles requires the CA, certificate and key files that are set to exist.
func checkWikiFiles(g *WikiGlobal, configDir string) error {
	files := []struct{ key, file string }{
		{"wiki.global.ca_file", g.CAFile},
		{"wiki.global.cert_file", g.CertFile},
		{"wiki.global.key_file", g.KeyFile},
	}
	for _, f := range files {
		if f.file == "" {
			continue
		}
		if _, err := os.Stat(g.Path(configDir, f.file)); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalid, f.key, err)
		}
	}
	return nil
}

// wikiGlobalValue is the effective value of a [wiki.global] key named by leaf.
func wikiGlobalValue(leaf string, cfg *Config) any {
	g := &cfg.Wiki.Global
	switch leaf {
	case "url":
		return g.URL
	case "ca_file":
		return g.CAFile
	case "cert_file":
		return g.CertFile
	case "key_file":
		return g.KeyFile
	case "timeout":
		return withDefault(g.Timeout, FormatDuration(defaultWikiTimeout))
	}
	return g.CacheOn()
}

// wikiGlobalDefault is the default of a [wiki.global] key the file doesn't set, and whether rule is one.
func wikiGlobalDefault(rule keyRule) (any, bool) {
	switch rule.key {
	case "wiki.global.timeout":
		return FormatDuration(defaultWikiTimeout), true
	case "wiki.global.cache":
		return true, true
	}
	return nil, false
}
