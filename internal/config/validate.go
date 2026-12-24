package config

import (
	"fmt"

	"github.com/polandy/skipper-cd/internal/uitheme"
)

// collectWarnings reports valid but suspicious settings; it runs after validateConfig accepted cfg.
func collectWarnings(cfg *Config) []string {
	var warnings []string
	// Under discovery an empty set is not suspicious: the repo may not be synced yet.
	if !cfg.StackDiscovery && len(cfg.Stacks) == 0 && !cfg.NixOSRebuild.IsEnabled() {
		warnings = append(warnings, "stack_discovery is off, no stacks are configured, and nixos_rebuild is disabled — skipper-cd has nothing to deploy; set stack_discovery: true, add entries under stacks:, or configure nixos_rebuild")
	}

	// Under discovery only the global flag activates the poller, so a per-stack self_heal: true alone never takes effect.
	if cfg.StackDiscovery && (cfg.SelfHeal == nil || !*cfg.SelfHeal) {
		for _, s := range cfg.Stacks {
			if s.SelfHeal != nil && *s.SelfHeal {
				warnings = append(warnings, fmt.Sprintf("stack %q sets self_heal: true, but stack_discovery is on and the global self_heal is off — under discovery only the global flag activates self-heal, so this override never takes effect; set the top-level self_heal: true instead", s.Name))
			}
		}
	}

	// command_timeout_seconds caps every command, so a larger hook timeout has no effect.
	for _, s := range cfg.Stacks {
		if s.Hooks.TimeoutSeconds > cfg.CommandTimeoutSeconds {
			warnings = append(warnings, fmt.Sprintf("stack %q: hooks.timeout_seconds (%d) exceeds command_timeout_seconds (%d) — the hook is capped to the lower value; raise command_timeout_seconds or lower hooks.timeout_seconds", s.Name, s.Hooks.TimeoutSeconds, cfg.CommandTimeoutSeconds))
		}
	}

	// Beyond the host palette two hosts share a colour, so it stops identifying a host (ADR-0048).
	if totalHosts := len(cfg.Peers) + 1; totalHosts > uitheme.HostColorCount {
		warnings = append(warnings, fmt.Sprintf("%d hosts are configured (this host plus %d peers) but only %d distinct host colours are available — some hosts will share a colour in the merged UI; reduce the number of peers to keep colours unique", totalHosts, len(cfg.Peers), uitheme.HostColorCount))
	}

	if w, ok := cfg.openUIWarning(); ok {
		warnings = append(warnings, w)
	}

	return warnings
}

// validateConfig checks every section after defaults; the first failure rejects the config.
func validateConfig(cfg *Config) error {
	for _, check := range []func() error{
		cfg.validateSource,
		cfg.validateHostPaths,
		cfg.validateServer,
		cfg.Icons.validate,
		cfg.validateStacks,
		cfg.NixOSRebuild.validate,
		cfg.validateSelfHeal,
		cfg.validateNotifications,
		func() error { return validatePeers(cfg.Peers) },
		func() error { return validateListen(cfg.ListenAddress, cfg.AllowedHosts) },
		cfg.validateHealthWatch,
		cfg.validateUpdateCheck,
		cfg.UpdateNotes.validate,
	} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}
