// Package nixos runs nixos-rebuild; it knows nothing of Docker, state, events or metrics.
package nixos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
)

// rebuildUnit is fixed for easy journalctl; deploys serialize, so only one runs at a time.
const rebuildUnit = "skipper-nixos-rebuild"

const defaultPollInterval = 2 * time.Second

// Rebuilder runs nixos-rebuild when nix files change.
type Rebuilder struct {
	runner       command.Runner
	out          Outputter // reads a failed unit's exit status; nil reports every failure alike
	pollInterval time.Duration
}

// New creates a Rebuilder with the given command runner and output reader.
func New(runner command.Runner, out Outputter) *Rebuilder {
	return &Rebuilder{runner: runner, out: out, pollInterval: defaultPollInterval}
}

// HashFiles hashes every *.nix file and flake.lock under repoDir, skipping hidden directories.
func HashFiles(repoDir string) (map[string]string, error) {
	hashes := make(map[string]string)

	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".nix") || name == "flake.lock" {
			hash, err := hashFile(path)
			if err != nil {
				return fmt.Errorf("hash %s: %w", path, err)
			}
			hashes[path] = hash
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", repoDir, err)
	}
	return hashes, nil
}

// Rebuild runs the switch in a detached transient unit and polls it; a child would deadlock the switch restarting skipper (ADR-0014).
func (r *Rebuilder) Rebuild(ctx context.Context, repoDir, flake string, timeout time.Duration) error {
	unit := rebuildUnit + ".service"
	// Free the fixed name from a prior run's lingering failed unit.
	_ = r.runner.Run(ctx, "", nil, "systemctl", "reset-failed", unit)

	args := []string{
		"--unit=" + rebuildUnit,
		// Without it the unit starts in / and a relative --flake cannot find flake.nix.
		"--same-dir",
		// Transient units start with a minimal environment; nixos-rebuild needs git, nix and systemd tooling on PATH.
		"--setenv=PATH=" + os.Getenv("PATH"),
		// Enforced by systemd, so the bound holds while skipper restarts mid-switch.
		fmt.Sprintf("--property=RuntimeMaxSec=%d", wholeSeconds(timeout)),
		"nixos-rebuild", "switch", "--flake", flake,
	}
	if err := r.runner.Run(ctx, repoDir, nil, "systemd-run", args...); err != nil {
		return fmt.Errorf("start nixos-rebuild unit: %w", err)
	}
	return r.waitForUnit(ctx, unit, timeout)
}

// waitForUnit probes with a background context so the outcome resolves even as shutdown cancels ctx.
func (r *Rebuilder) waitForUnit(ctx context.Context, unit string, timeout time.Duration) error {
	for {
		if ctx.Err() != nil {
			// Shutdown: the switch is likely restarting skipper; the detached unit completes it.
			return ctx.Err()
		}
		if !r.unitActive(unit) {
			if r.unitFailed(unit) {
				if failed, ok := r.activatedWithFailedUnits(unit); ok {
					return failed
				}
				return fmt.Errorf("nixos-rebuild switch failed (see: journalctl -u %s); a rebuild running longer than nixos_rebuild.timeout_seconds (%d) is stopped", unit, wholeSeconds(timeout))
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.pollInterval):
		}
	}
}

// wholeSeconds is d as the integer seconds systemd and the config key use.
func wholeSeconds(d time.Duration) int64 {
	return int64(d / time.Second)
}

// unitActive reports whether the unit is still activating or running.
func (r *Rebuilder) unitActive(unit string) bool {
	return r.runner.Run(context.Background(), "", nil, "systemctl", "is-active", "--quiet", unit) == nil
}

// unitFailed reports whether the unit ended failed; a garbage-collected unit is not.
func (r *Rebuilder) unitFailed(unit string) bool {
	return r.runner.Run(context.Background(), "", nil, "systemctl", "is-failed", "--quiet", unit) == nil
}

// DiffHashes returns new or changed paths, never SystemDrvKey.
func DiffHashes(current, prev map[string]string) []string {
	var changed []string
	for path, hash := range current {
		if path != SystemDrvKey && prev[path] != hash {
			changed = append(changed, path)
		}
	}
	return changed
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
