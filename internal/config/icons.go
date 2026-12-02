package config

import (
	"fmt"
	"path/filepath"
)

// The icons section: how the web UI resolves and caches stack icons.

// IconsConfig configures how the web UI resolves and caches stack icons.
type IconsConfig struct {
	// CacheDir is where fetched icons are cached; must be absolute.
	CacheDir string `yaml:"cache_dir"`

	// SourceURL is the icon-set base URL.
	SourceURL string `yaml:"source_url"`
}

// Icons are fetched from <source_url>/<format>/<slug>.<format> (svg, then png, webp).
const (
	defaultIconCacheDir  = "/var/lib/skipper/icons"
	defaultIconSourceURL = "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons"
)

// applyDefaults fills the omitted icons fields.
func (ic *IconsConfig) applyDefaults() {
	if ic.CacheDir == "" {
		ic.CacheDir = defaultIconCacheDir
	}
	if ic.SourceURL == "" {
		ic.SourceURL = defaultIconSourceURL
	}
}

// validate checks the icons section; defaults are applied first.
func (ic *IconsConfig) validate() error {
	// A relative path would resolve against skipper's cwd.
	if !filepath.IsAbs(ic.CacheDir) {
		return fmt.Errorf("icons.cache_dir %q must be an absolute path (start it with \"/\")", ic.CacheDir)
	}
	return nil
}
