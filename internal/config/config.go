// Package config handles loading and validating the skipper.yml configuration file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/repourl"
	"gopkg.in/yaml.v3"
)

// Config holds the full skipper-cd configuration.
type Config struct {
	// RepoURL is the Git remote of the deploy repo, cloned to RepoDir.
	RepoURL string `yaml:"repo_url"`

	// RepoDir is the local clone directory; must be absolute, since internal/git uses it verbatim.
	RepoDir string `yaml:"repo_dir"`

	// StateDir holds state.yaml and the other persisted files; defaults to the parent of RepoDir.
	StateDir string `yaml:"state_dir"`

	// RepoWebURL is the forge page commit SHAs link to; derived from RepoURL when empty, must be http(s) since the browser follows it.
	RepoWebURL string `yaml:"repo_web_url"`

	// Branch is the Git branch to track. Defaults to "main".
	Branch string `yaml:"branch"`

	// VarsFile is an optional KEY=VALUE file injected into every stack's environment; checked at Load as a host path.
	VarsFile string `yaml:"vars_file"`

	// CommandTimeoutSeconds bounds a single shell command before it is killed.
	CommandTimeoutSeconds int `yaml:"command_timeout_seconds"`

	// LogFormat is "pretty" (default), "text" (logfmt) or "json".
	LogFormat string `yaml:"log_format"`

	// StacksBaseDir holds one subdirectory per stack, relative to repo_dir; Load resolves it to an absolute path (empty = repo root).
	StacksBaseDir string `yaml:"stacks_base_dir"`

	// ProjectDirectoryBase derives a stack's project_directory as <base>/<name> when unset (ADR-0045); must be absolute.
	ProjectDirectoryBase string `yaml:"project_directory_base"`

	// ProjectDirectorySync fast-forwards the project_directory_base checkout once per run (ADR-0060); host policy, never in ConfigHash.
	ProjectDirectorySync bool `yaml:"project_directory_sync"`

	// WebhookSecret is the HMAC secret push webhooks are signed with; empty disables /webhook, valid only while reconcile runs.
	WebhookSecret string `yaml:"webhook_secret"`

	// Port is the webhook/UI HTTP port. Defaults to 8080.
	Port int `yaml:"port"`

	// MetricsPort is the Prometheus /metrics HTTP port. Defaults to 9120.
	MetricsPort int `yaml:"metrics_port"`

	// ListenAddress is the IP the webhook/UI server binds to; empty means every interface.
	ListenAddress string `yaml:"listen_address"`

	// AllowedHosts lists the Host header values the UI answers; empty answers any.
	AllowedHosts []string `yaml:"allowed_hosts"`

	// Stacks is the stack set without discovery, or the per-stack override list under it (ADR-0043).
	Stacks []Stack `yaml:"stacks"`

	// StackDiscovery discovers the stack set from stacks_base_dir on every sync (ADR-0034); Load defaults it to true, the zero value is false.
	StackDiscovery bool `yaml:"stack_discovery"`

	// UIEnabled serves the web UI; nil defaults to true and Load normalizes it, so it is never nil after Load.
	UIEnabled *bool `yaml:"ui_enabled"`

	// Autosync is the global default for deploying detected changes; nil means on.
	Autosync *bool `yaml:"autosync"`

	// Rollback is the global rollback policy; nil means RollbackAlways (ADR-0050, ADR-0074).
	Rollback *RollbackPolicy `yaml:"rollback"`

	// UpdateCheck configures the registry update check (ADR-0054); omitted runs it at the defaults.
	UpdateCheck *UpdateCheck `yaml:"update_check"`

	// UpdateNotes configures release notes and the optional model; omitted fetches release lists only.
	UpdateNotes *UpdateNotes `yaml:"update_notes"`

	// NixOSRebuild configures nixos-rebuild on nix changes; omitted disables it.
	NixOSRebuild *NixOSRebuild `yaml:"nixos_rebuild"`

	// Icons configures service-icon resolution for the web UI.
	Icons IconsConfig `yaml:"icons"`

	// Notifications lists outbound deploy notification targets (ADR-0020).
	Notifications []NotificationTarget `yaml:"notifications"`

	// HostName is this instance's label in the multi-host UI (ADR-0048); defaults to the OS hostname.
	HostName string `yaml:"host_name"`

	// Peers lists instances whose read data this one fans in (ADR-0048); peers need no reciprocal config.
	Peers []Peer `yaml:"peers"`

	// UITheme selects the web UI palette (see uitheme.ValidThemes); defaults to "catppuccin".
	UITheme string `yaml:"ui_theme"`

	// UIURL is the address the web UI is opened under, linked from notifications.
	UIURL string `yaml:"ui_url"`

	// UIThemeSwitcher enables the per-browser theme picker; off keeps the palette a reliable per-instance marker.
	UIThemeSwitcher bool `yaml:"ui_theme_switcher"`

	// RuntimeHealthPollIntervalSeconds sets the health poll cadence (ADR-0027); nil means 30, 0 disables.
	RuntimeHealthPollIntervalSeconds *int `yaml:"runtime_health_poll_interval_seconds"`

	// ReconcileIntervalSeconds re-runs sync and deploy on a timer so a lost webhook cannot leave drift (ADR-0028); nil means 300, 0 disables.
	ReconcileIntervalSeconds *int `yaml:"reconcile_interval_seconds"`

	// SelfHeal is the global self-heal default (ADR-0029); nil means off. It needs a positive health poll interval.
	SelfHeal *bool `yaml:"self_heal"`

	// SelfHealMinUnhealthyPolls debounces self-heal so it does not race Docker's own restart policy (ADR-0029).
	SelfHealMinUnhealthyPolls int `yaml:"self_heal_min_unhealthy_polls"`

	// SelfHealMaxAttempts caps corrective redeploys per outage before heal_exhausted (ADR-0029).
	SelfHealMaxAttempts int `yaml:"self_heal_max_attempts"`

	// SelfHealCooldownSeconds is the minimum gap between corrective redeploys; nil means 60, 0 disables.
	SelfHealCooldownSeconds *int `yaml:"self_heal_cooldown_seconds"`

	// HealthWatch configures the health watchdog (ADR-0031); omitted disables it.
	HealthWatch *HealthWatch `yaml:"health_watch"`

	// DeviationCheck compares running containers with what was applied (ADR-0079); on by default.
	DeviationCheck DeviationCheck `yaml:"deviation_check"`

	// Warnings lists non-fatal issues Load found; the caller logs each one.
	Warnings []string `yaml:"-"`
}

// EffectiveRepoWebURL returns the forge URL without trailing slash, explicit or derived; "" when none.
func (c *Config) EffectiveRepoWebURL() string {
	if c.RepoWebURL != "" {
		return strings.TrimRight(c.RepoWebURL, "/")
	}
	return repourl.WebURL(c.RepoURL)
}

// StackByName returns the configured stack with the given name.
func (c *Config) StackByName(name string) (Stack, bool) {
	for _, s := range c.Stacks {
		if s.Name == name {
			return s, true
		}
	}
	return Stack{}, false
}

// stackFlag resolves a per-stack override, else def; an unknown name gets def, never a stale override.
func stackFlag[T any](stacks []Stack, name string, override func(Stack) *T, def T) T {
	for _, s := range stacks {
		if s.Name == name {
			if v := override(s); v != nil {
				return *v
			}
			break
		}
	}
	return def
}

// DeviationCheckFor reports whether the stack's containers are compared: the check is on and the stack did not opt out.
func (c *Config) DeviationCheckFor(stack Stack) bool {
	return c.DeviationCheckEnabled() && (stack.DeviationCheck == nil || *stack.DeviationCheck)
}

// Load reads and validates the configuration file at the given path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}
	cfg, err := decode(data)
	if err != nil {
		return nil, err
	}
	cfg.applyDefaults()
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	cfg.resolveStacksBaseDir()
	cfg.UpdateNotes.trimURL()
	cfg.Warnings = collectWarnings(cfg)
	return cfg, nil
}

// decode parses data strictly into a Config carrying the pre-decode defaults.
func decode(data []byte) (*Config, error) {
	// Retired keys first, so an un-migrated config learns the new name instead of a generic unknown-key error.
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse config file: %w", err)
	}
	if err := checkRenamedKeys(&doc); err != nil {
		return nil, err
	}

	cfg := newConfig()
	// KnownFields: a typo or retired key must fail, not leave a believed setting silently ignored (ADR-0043).
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		// io.EOF is an empty document — no keys to apply, defaults stand.
		return nil, fmt.Errorf("parse config file: %w — check the key spelling and value types against docs/user/configuration.md; unknown keys are rejected rather than ignored", err)
	}

	// Probe for an omitted stack_discovery key to default it to true (ADR-0043).
	var probe struct {
		StackDiscovery *bool `yaml:"stack_discovery"`
	}
	if yaml.Unmarshal(data, &probe) == nil && probe.StackDiscovery == nil {
		cfg.StackDiscovery = true
	}
	return cfg, nil
}

// applyDefaults fills every omitted field, section by section.
func (c *Config) applyDefaults() {
	c.applySourceDefaults()
	c.applyServerDefaults()
	c.Icons.applyDefaults()
	c.applyNotificationsDefaults()
	c.applySelfHealDefaults()
	c.HealthWatch.applyDefaults()
	c.DeviationCheck.applyDefaults()
	c.applyStacksDefaults()
}

// DefaultRepoDir is the clone directory when repo_dir is omitted; git.NewRepoSync keeps the same fallback.
const DefaultRepoDir = "/var/lib/skipper/repo"

// ReservedStackName is the NixOS rebuild state/event key (mirrored as deploy.NixosStateKey).
const ReservedStackName = "_nixos"

// ReservedConfigStackName is the event key for repo stack-config failures (ADR-0034, mirrored as deploy.ConfigStateKey).
const ReservedConfigStackName = "_config"

// ReservedProjectDirStackName is the event key of the project_directory fast-forward (ADR-0060, mirrored as deploy.ProjectDirStateKey).
const ReservedProjectDirStackName = "_project_dir"

// reservedStackNames name run-level phases, never a Compose project, so no configured stack may take one.
var reservedStackNames = []string{ReservedStackName, ReservedConfigStackName, ReservedProjectDirStackName}

// IsReservedStackName reports whether name is a pseudo-stack key.
func IsReservedStackName(name string) bool {
	return slices.Contains(reservedStackNames, name)
}

// ReservedStackNames returns the pseudo-stack keys, for error messages.
func ReservedStackNames() []string { return slices.Clone(reservedStackNames) }
