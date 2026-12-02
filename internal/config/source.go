package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// defaultBranch is the branch tracked when branch is omitted.
const defaultBranch = "main"

const defaultReconcileIntervalSeconds = 300

// applySourceDefaults fills the omitted repo and sync fields.
func (c *Config) applySourceDefaults() {
	if c.RepoDir == "" {
		// Applied here so stacks_base_dir resolves against the effective clone path.
		c.RepoDir = DefaultRepoDir
	}
	if c.StateDir == "" {
		c.StateDir = filepath.Dir(c.RepoDir)
	}
	if c.Branch == "" {
		c.Branch = defaultBranch
	}
	if c.ReconcileIntervalSeconds == nil {
		d := defaultReconcileIntervalSeconds
		c.ReconcileIntervalSeconds = &d
	}
}

// validateSource checks the repo and sync fields; defaults are applied first.
func (c *Config) validateSource() error {
	if c.RepoURL == "" {
		return fmt.Errorf("repo_url is required")
	}
	// With reconcile off too, nothing would deploy past the startup sync.
	if c.WebhookSecret == "" && c.ReconcileIntervalSeconds != nil && *c.ReconcileIntervalSeconds == 0 {
		return fmt.Errorf("webhook_secret is empty (which disables the /webhook endpoint) and reconcile_interval_seconds is 0, so nothing would deploy after startup — set webhook_secret to enable push-triggered deploys, or set reconcile_interval_seconds > 0 (default 300) to converge on a timer")
	}
	if c.ReconcileIntervalSeconds != nil && *c.ReconcileIntervalSeconds < 0 {
		return fmt.Errorf("reconcile_interval_seconds must be >= 0, got %d", *c.ReconcileIntervalSeconds)
	}
	// git uses repo_dir verbatim; a relative one would resolve against skipper's cwd.
	if !filepath.IsAbs(c.RepoDir) {
		return fmt.Errorf("repo_dir %q must be an absolute path (start it with \"/\"), or leave it empty to use the default %s", c.RepoDir, DefaultRepoDir)
	}
	if !filepath.IsAbs(c.StateDir) {
		return fmt.Errorf("state_dir %q must be an absolute path (start it with \"/\"), or leave it empty to use the parent of repo_dir", c.StateDir)
	}
	// Every UI commit link uses it as href, so a non-web or script URL must not reach the page.
	if c.RepoWebURL != "" {
		if u, err := url.Parse(c.RepoWebURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("repo_web_url %q must be an http(s) URL of the repository's page on the forge, e.g. \"https://forge.example.com/owner/repo\" — or leave it empty to derive it from repo_url", c.RepoWebURL)
		}
	}
	// An absolute or "../" value could point outside the clone, breaking invariant 1.
	if filepath.IsAbs(c.StacksBaseDir) {
		return fmt.Errorf("stacks_base_dir %q must be relative to repo_dir (the repo clone), not absolute — drop the leading \"/\" and the repo_dir prefix (e.g. \"stacks\" for <repo_dir>/stacks)", c.StacksBaseDir)
	}
	if rel := filepath.Clean(c.StacksBaseDir); rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("stacks_base_dir %q must stay inside repo_dir (the repo clone) — it must not escape via \"../\"", c.StacksBaseDir)
	}
	return nil
}

// resolveStacksBaseDir makes the validated stacks_base_dir absolute once; empty means the repo root.
func (c *Config) resolveStacksBaseDir() {
	c.StacksBaseDir = filepath.Join(c.RepoDir, c.StacksBaseDir)
}
