package config

import (
	"fmt"
	"time"

	"github.com/polandy/skipper-cd/internal/nixos"
)

// NixOS change detection modes (nixos_rebuild.change_detection).
const (
	// NixOSChangeDetectionFiles rebuilds when any *.nix file or flake.lock changed.
	NixOSChangeDetectionFiles = "files"
	// NixOSChangeDetectionDerivation rebuilds when the system derivation changed (ADR-0065); the default.
	NixOSChangeDetectionDerivation = "derivation"
)

// NixOSRebuild configures automatic NixOS rebuilds.
type NixOSRebuild struct {
	Enabled *bool  `yaml:"enabled"` // nil = true when section present
	Flake   string `yaml:"flake"`   // e.g. ".#host-a", required when enabled
	// ChangeDetection is NixOSChangeDetectionDerivation (also when empty) or NixOSChangeDetectionFiles.
	ChangeDetection string `yaml:"change_detection"`
	// TimeoutSeconds bounds the rebuild unit; 0 means DefaultNixOSRebuildTimeoutSeconds.
	TimeoutSeconds int `yaml:"timeout_seconds"`
}

// DefaultNixOSRebuildTimeoutSeconds bounds a rebuild whose timeout_seconds is unset.
const DefaultNixOSRebuildTimeoutSeconds = 3600

// Timeout returns the effective rebuild timeout.
func (n *NixOSRebuild) Timeout() time.Duration {
	if n == nil || n.TimeoutSeconds == 0 {
		return DefaultNixOSRebuildTimeoutSeconds * time.Second
	}
	return time.Duration(n.TimeoutSeconds) * time.Second
}

// IsEnabled is false for an omitted section, true for one without enabled:, else the explicit value.
func (n *NixOSRebuild) IsEnabled() bool {
	if n == nil {
		return false
	}
	if n.Enabled == nil {
		return true
	}
	return *n.Enabled
}

// ComparesDerivation reports whether rebuilds compare the system derivation rather than file hashes.
func (n *NixOSRebuild) ComparesDerivation() bool {
	return n != nil && n.ChangeDetection != NixOSChangeDetectionFiles
}

// validate checks an enabled nixos_rebuild section.
func (n *NixOSRebuild) validate() error {
	if !n.IsEnabled() {
		return nil
	}
	if n.Flake == "" {
		return fmt.Errorf("nixos_rebuild.flake is required when nixos_rebuild is enabled")
	}
	if n.TimeoutSeconds < 0 {
		return fmt.Errorf("nixos_rebuild.timeout_seconds must not be negative, got %d; omit it for the default of %d", n.TimeoutSeconds, DefaultNixOSRebuildTimeoutSeconds)
	}
	switch n.ChangeDetection {
	case "", NixOSChangeDetectionFiles, NixOSChangeDetectionDerivation:
	default:
		return fmt.Errorf("nixos_rebuild.change_detection must be %q or %q, got %q",
			NixOSChangeDetectionFiles, NixOSChangeDetectionDerivation, n.ChangeDetection)
	}
	if n.ComparesDerivation() {
		if _, _, ok := nixos.ParseFlake(n.Flake); !ok {
			return fmt.Errorf("nixos_rebuild.flake: %q names no flake reference; change_detection: %s needs <ref>[#<name>], e.g. \".#myhost\"",
				n.Flake, NixOSChangeDetectionDerivation)
		}
	}
	return nil
}
