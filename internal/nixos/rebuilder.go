// Package nixos runs nixos-rebuild; it knows nothing of Docker, state, events or metrics.
package nixos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

// rebuildUnit is fixed for easy journalctl; deploys serialize, so only one runs at a time.
const rebuildUnit = "skipper-nixos-rebuild"

// signalExitScript runs its arguments and turns a stop signal into exit 143, even if they catch it (ADR-0014).
const signalExitScript = `trap "exit 143" TERM INT HUP; "$@"; exit $?`

// stopSignalStatus is signalExitScript's exit status.
const stopSignalStatus = "143"

// ErrNotStarted marks a rebuild whose unit skipper could not start; nothing was applied.
var ErrNotStarted = errors.New("nixos-rebuild unit was not started")

const defaultPollInterval = 2 * time.Second

// Rebuilder runs nixos-rebuild when nix files change.
type Rebuilder struct {
	runner       command.Runner
	out          Outputter // reads the unit's state and a failed unit's exit status; required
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
func (r *Rebuilder) Rebuild(ctx context.Context, repoDir, flake string, timeout time.Duration, resultPath string) error {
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
		// The unit records its own end: a stopped one reads like a finished one.
		"--setenv=" + resultEnv + "=" + resultPath,
		"--property=" + recordResult,
		// Absolute, since the NixOS service PATH has no sh; the first nixos-rebuild is only the script's $0.
		"/bin/sh", "-c", signalExitScript, "nixos-rebuild",
		"nixos-rebuild", "switch", "--flake", flake,
	}
	if err := r.runner.Run(ctx, repoDir, nil, "systemd-run", args...); err != nil {
		return fmt.Errorf("%w: %w", ErrNotStarted, err)
	}
	return r.waitForUnit(ctx, unit, timeout, func() error { return r.recordedOutcome(unit, resultPath, timeout) })
}

// waitForUnit polls the unit's state with a background context so the outcome resolves even as shutdown cancels ctx; ended judges a unit that stopped without reading failed.
func (r *Rebuilder) waitForUnit(ctx context.Context, unit string, timeout time.Duration, ended func() error) error {
	unreadable := 0
	for {
		if ctx.Err() != nil {
			// Shutdown: the switch is likely restarting skipper; the detached unit completes it.
			return ctx.Err()
		}
		state, err := r.unitState(unit)
		switch {
		case err != nil:
			unreadable++
			if unreadable >= maxUnreadablePolls {
				return fmt.Errorf("%w %s: %w", ErrUnitUnreadable, unit, err)
			}
		case state.running():
			unreadable = 0
		case state.failed():
			return r.failedOutcome(unit, state.result, timeout)
		default:
			return ended()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.pollInterval):
		}
	}
}

func switchFailed(unit string, timeout time.Duration) error {
	return fmt.Errorf("nixos-rebuild switch failed (see: journalctl -u %s); a rebuild running longer than nixos_rebuild.timeout_seconds (%d) is stopped", unit, wholeSeconds(timeout))
}

// maxUnreadablePolls consecutive failed state reads end the wait; one blip must not fail a running switch.
const maxUnreadablePolls = 5

// unitState is a unit's `systemctl show -p ActiveState,Result`.
type unitState struct {
	active string
	result string
}

// running reports whether the unit is still starting, running or stopping.
func (u unitState) running() bool {
	switch u.active {
	case "active", "activating", "deactivating", "reloading":
		return true
	}
	return false
}

// failed reports whether the unit ended failed; a garbage-collected unit reads inactive with Result=success.
func (u unitState) failed() bool {
	return u.active == "failed" || (u.active == "inactive" && u.result != "" && u.result != "success")
}

// unitState reads the unit's state in one call; an unreadable or incomplete answer is an error, never "finished".
func (r *Rebuilder) unitState(unit string) (unitState, error) {
	if r.out == nil {
		return unitState{}, errors.New("no output-capturing runner to read the unit state")
	}
	out, err := r.out.Output(context.Background(), "", "systemctl", "show", "-p", "ActiveState", "-p", "Result", unit)
	if err != nil {
		return unitState{}, err
	}
	props := parseProperties(string(out))
	if props["ActiveState"] == "" {
		return unitState{}, fmt.Errorf("systemctl show %s answered no ActiveState", unit)
	}
	return unitState{active: props["ActiveState"], result: props["Result"]}, nil
}

// wholeSeconds is d as the integer seconds systemd and the config key use.
func wholeSeconds(d time.Duration) int64 {
	return int64(d / time.Second)
}

// DiffHashes returns new, changed and deleted paths, never SystemDrvKey.
func DiffHashes(current, prev map[string]string) []string {
	var changed []string
	for path, hash := range current {
		if path != SystemDrvKey && prev[path] != hash {
			changed = append(changed, path)
		}
	}
	for path := range prev {
		if _, ok := current[path]; !ok && path != SystemDrvKey {
			changed = append(changed, path)
		}
	}
	sort.Strings(changed)
	return changed
}

func hashFile(path string) (string, error) {
	f, err := regularfile.Open(path, regularfile.FollowLinks)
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
