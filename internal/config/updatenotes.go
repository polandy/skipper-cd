package config

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// UpdateNotes configures what skipper reports about the needs of an update; it never deploys anything.
type UpdateNotes struct {
	// Sources fetches release lists for images that have an update; default true.
	Sources *bool `yaml:"sources"`
	// URL is an Ollama-compatible address; empty means no model.
	URL string `yaml:"url"`
	// Model is the model name sent to URL; required with URL.
	Model string `yaml:"model"`
	// ReadAhead is "major" (default) or "off".
	ReadAhead string `yaml:"read_ahead"`
	// TimeoutSeconds bounds one request to the model; default 120.
	TimeoutSeconds *int `yaml:"timeout_seconds"`
}

// Values of update_notes.read_ahead.
const (
	ReadAheadMajor = "major"
	ReadAheadOff   = "off"
)

const (
	defaultUpdateNotesTimeoutSeconds = 120
	minUpdateNotesTimeoutSeconds     = 10
	maxUpdateNotesTimeoutSeconds     = 600
)

// UpdateNotesSources reports whether release lists are fetched; never without the update check.
func (c *Config) UpdateNotesSources() bool {
	if c.UpdateCheckInterval() == 0 {
		return false
	}
	return c.UpdateNotes == nil || c.UpdateNotes.Sources == nil || *c.UpdateNotes.Sources
}

// UpdateNotesModel returns the model address and name; ok is false without a model.
func (c *Config) UpdateNotesModel() (url, model string, ok bool) {
	if c.UpdateNotes == nil || c.UpdateNotes.URL == "" {
		return "", "", false
	}
	return c.UpdateNotes.URL, c.UpdateNotes.Model, true
}

// UpdateNotesReadAhead reports whether notes of major updates are read ahead.
func (c *Config) UpdateNotesReadAhead() bool {
	return c.UpdateNotes == nil || c.UpdateNotes.ReadAhead != ReadAheadOff
}

// UpdateNotesTimeout bounds one request to the model.
func (c *Config) UpdateNotesTimeout() time.Duration {
	if c.UpdateNotes != nil && c.UpdateNotes.TimeoutSeconds != nil {
		return time.Duration(*c.UpdateNotes.TimeoutSeconds) * time.Second
	}
	return defaultUpdateNotesTimeoutSeconds * time.Second
}

// ReleaseNotesFor returns the configured release notes address of a stack's service, or "".
func (c *Config) ReleaseNotesFor(stacks []Stack, stack, service string) string {
	for _, s := range stacks {
		if s.Name == stack {
			return s.ReleaseNotes[service]
		}
	}
	return ""
}

// trimURL runs after validate, which must see the value as written.
func (un *UpdateNotes) trimURL() {
	if un != nil {
		un.URL = strings.TrimRight(un.URL, "/")
	}
}

// validate checks a present update_notes section; errors name the full key.
func (un *UpdateNotes) validate() error {
	if un == nil {
		return nil
	}
	if un.URL != "" {
		if err := validateModelURL(un.URL); err != nil {
			return err
		}
		if un.Model == "" {
			return fmt.Errorf("update_notes.model: is empty; name the model the server at update_notes.url should use, for example gemma4:26b-mlx")
		}
	} else if un.Model != "" {
		return fmt.Errorf("update_notes.url: is empty but update_notes.model is set; set the address or remove the model")
	}
	if un.ReadAhead != "" && un.ReadAhead != ReadAheadMajor && un.ReadAhead != ReadAheadOff {
		return fmt.Errorf("update_notes.read_ahead: %q is not known; use %q or %q", un.ReadAhead, ReadAheadMajor, ReadAheadOff)
	}
	if t := un.TimeoutSeconds; t != nil && (*t < minUpdateNotesTimeoutSeconds || *t > maxUpdateNotesTimeoutSeconds) {
		return fmt.Errorf("update_notes.timeout_seconds: must be between %d and %d, got %d", minUpdateNotesTimeoutSeconds, maxUpdateNotesTimeoutSeconds, *t)
	}
	return nil
}

// validateModelURL accepts a base address the API path can be appended to.
func validateModelURL(raw string) error {
	u, err := url.Parse(raw)
	usable := err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
	refused := !usable || strings.ContainsAny(raw, "?#")
	// A refused value with "@" may hold a password; "?" or "#" before it hides the user info from Parse.
	if (err == nil && u.User != nil) || (refused && strings.Contains(raw, "@")) {
		return fmt.Errorf("update_notes.url: must not contain credentials")
	}
	if refused {
		return fmt.Errorf("update_notes.url: %q is not an absolute http(s) URL; set it to the address of an Ollama-compatible server, for example http://model-host:11434", raw)
	}
	return nil
}

// Forge address forms of release_notes: exactly owner and repository.
var (
	publicForgeSource = regexp.MustCompile(`^https://(github\.com|gitlab\.com|codeberg\.org)/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
	giteaSource       = regexp.MustCompile(`^gitea\+https://[^/?#@]+/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
)

const (
	versionPlaceholder = "{version}"
	giteaPrefix        = "gitea+"
	releaseNotesAdvice = "use https://github.com/owner/repo, https://gitlab.com/owner/repo, https://codeberg.org/owner/repo, gitea+https://host/owner/repo or an https page address that contains " + versionPlaceholder
)

// validateReleaseNotes checks a stack's release_notes, in service order so the reported entry is stable.
func validateReleaseNotes(notes map[string]string) error {
	for _, service := range slices.Sorted(maps.Keys(notes)) {
		value := notes[service]
		if isReleaseNotesSource(value) {
			continue
		}
		if strings.Contains(value, "@") {
			return fmt.Errorf("release_notes.%s: a value with \"@\" that skipper cannot read is not repeated here, it may hold a password; %s", service, releaseNotesAdvice)
		}
		return fmt.Errorf("release_notes.%s: %q is not a source skipper can read; %s", service, value, releaseNotesAdvice)
	}
	return nil
}

func isReleaseNotesSource(value string) bool {
	if publicForgeSource.MatchString(value) {
		return true
	}
	if giteaSource.MatchString(value) {
		return hasUsableHost(strings.TrimPrefix(value, giteaPrefix))
	}
	if !strings.Contains(value, versionPlaceholder) {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// hasUsableHost refuses an address without a hostname or with a malformed host or port.
func hasUsableHost(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Hostname() != "" && !strings.HasSuffix(u.Host, ":")
}
