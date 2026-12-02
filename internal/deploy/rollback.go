package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// ErrRolledBack marks a failed deploy whose rollback succeeded; drives the rolled_back event.
var ErrRolledBack = errors.New("rolled back to previous version")

// ErrRollbackUnhealthy marks a rollback whose restored version also failed the health gate; drives rolled_back_unhealthy.
var ErrRollbackUnhealthy = errors.New("rolled back but still unhealthy")

// ErrNewVersionFailed marks a change that failed after it started, rollback or not; such a change is held (ADR-0062).
var ErrNewVersionFailed = errors.New("new version failed after it started")

// errNewVersionMark tags ErrNewVersionFailed without changing the error text the event and UI show.
var errNewVersionMark error = silentMark{ErrNewVersionFailed}

// errRolledForward marks an unhealthy rollback whose roll-forward passed every gate, recorded as a success (ADR-0072).
var errRolledForward = errors.New("rolled forward to the new version")

// silentMark is an error with no text of its own that unwraps to target.
type silentMark struct{ target error }

func (m silentMark) Error() string { return "" }
func (m silentMark) Unwrap() error { return m.target }

// rollBackFailedDeploy rolls back unless the policy skips it, wrapping ErrRolledBack or ErrRollbackUnhealthy for the event status.
func (d *Deployer) rollBackFailedDeploy(ctx context.Context, run stackRun, compose *composeFile, state *persistedState, stage string, cause error) error {
	// A skipped restore leaves the failed version running and held (ADR-0050).
	switch rollbackPolicyOf(run.stack) {
	case config.RollbackNever:
		slog.Error(stage+" failed; automatic rollback is disabled for this stack, leaving the failed version running for inspection", "stack", run.stack.Name, "err", cause)
		return fmt.Errorf("%s: %w%w", stage, cause, errNewVersionMark)
	case config.RollbackPatchOnly:
		// Restoring an older image over data a bigger update migrated (ADR-0074).
		if reason := updateBeyondPatch(compose, state.imagesFor(run.stack.Name)); reason != "" {
			slog.Error(stage+" failed; rollback skipped (rollback: patch_only), leaving the failed version running for inspection", "stack", run.stack.Name, "reason", reason, "err", cause)
			return fmt.Errorf("%s: %w (rollback skipped: %s)%w", stage, cause, reason, errNewVersionMark)
		}
	}

	slog.Error(stage+" failed, attempting rollback", "stack", run.stack.Name, "err", cause)

	if rbErr := d.rollbackStack(ctx, run, state); rbErr != nil {
		if errors.Is(rbErr, ErrRollbackUnhealthy) {
			slog.Error("rollback ran but the restored version is still unhealthy", "stack", run.stack.Name, "err", rbErr)
			if errors.Is(rbErr, errStillStarting) {
				return fmt.Errorf("%s: %w (%w)%w", stage, cause, rbErr, errNewVersionMark)
			}
			fwdErr := d.rollForward(ctx, run)
			if fwdErr == nil {
				slog.Warn("rolled forward: the new version passed its gates on the second try", "stack", run.stack.Name, "first_failure", cause)
				return fmt.Errorf("%s: %w (%w)", stage, cause, errRolledForward)
			}
			slog.Error("roll-forward to the new version failed too", "stack", run.stack.Name, "err", fwdErr)
			return fmt.Errorf("%s: %w (%w; roll-forward also failed: %w)%w", stage, cause, rbErr, fwdErr, errNewVersionMark)
		}
		slog.Error("rollback failed", "stack", run.stack.Name, "err", rbErr)
		return fmt.Errorf("%s: %w (rollback also failed: %w)%w", stage, cause, rbErr, errNewVersionMark)
	}
	slog.Info("rollback successful, old containers restored", "stack", run.stack.Name)
	metrics.DeployRollbacks.WithLabelValues(run.stack.Name).Inc()
	return fmt.Errorf("%s: %w (%w)%w", stage, cause, ErrRolledBack, errNewVersionMark)
}

// rollbackStack ups the compose file from the stack's base commit (ADR-0061), rerunning the health gate if any; failures wrap ErrRollbackUnhealthy.
func (d *Deployer) rollbackStack(ctx context.Context, run stackRun, state *persistedState) error {
	base := state.baseCommitFor(run.stack.Name)
	if d.commitReader == nil || base == "" {
		return fmt.Errorf("no previous commit available for rollback")
	}

	rbRun, cleanup, err := d.runAtCommit(ctx, run, base)
	if err != nil {
		return err
	}
	defer cleanup()

	slog.Info("rolling back with previous compose file", "stack", run.stack.Name, "commit", base)
	if err := d.runDockerCompose(ctx, rbRun, "up", "-d"); err != nil {
		if run.stack.DeployHealthCheck != nil {
			return fmt.Errorf("restored version did not come up healthy: %w (%w)", err, ErrRollbackUnhealthy)
		}
		return err
	}
	if err := d.awaitReady(ctx, rbRun); err != nil {
		return fmt.Errorf("restored version did not come up healthy: %w (%w)", err, ErrRollbackUnhealthy)
	}
	if err := d.probeHealthURL(ctx, run.stack.DeployHealthCheck); err != nil {
		return fmt.Errorf("restored version failed the health probe: %w (%w)", err, ErrRollbackUnhealthy)
	}
	return nil
}

// rollForward reapplies the new version once after an unhealthy rollback (ADR-0072): a plain up, since a rollout cutover has nothing healthy left to protect, then the same gates.
func (d *Deployer) rollForward(ctx context.Context, run stackRun) error {
	slog.Warn("rolling forward to the new version once", "stack", run.stack.Name)
	if err := d.runDockerCompose(ctx, run, "up", "-d", "--remove-orphans"); err != nil {
		return fmt.Errorf("docker compose up: %w", err)
	}
	if stage, err := d.verifyNewVersion(ctx, run); err != nil {
		return fmt.Errorf("%s: %w", stage, err)
	}
	return nil
}

// runAtCommit applies the compose file as of commit via a temp file, keeping --project-directory (Invariant 3) and dropping the build override (ADR-0057).
// Relative include:/extends: files do not resolve from the temp copy, so such a stack's restore fails and is reported as a failed rollback.
func (d *Deployer) runAtCommit(ctx context.Context, run stackRun, commit string) (stackRun, func(), error) {
	content, err := d.commitReader.FileAtCommit(ctx, commit, run.composePath)
	if err != nil {
		return stackRun{}, nil, fmt.Errorf("retrieve old compose file: %w", err)
	}

	tmpFile, err := os.CreateTemp("", "skipper-restored-*.yml")
	if err != nil {
		return stackRun{}, nil, fmt.Errorf("create temp file: %w", err)
	}
	cleanup := func() {
		if err := os.Remove(tmpFile.Name()); err != nil {
			slog.Warn("could not remove restored compose file", "path", tmpFile.Name(), "err", err)
		}
	}
	if _, err := tmpFile.Write(content); err != nil {
		tmpFile.Close()
		cleanup()
		return stackRun{}, nil, fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return stackRun{}, nil, fmt.Errorf("write temp file: %w", err)
	}

	restored := run
	restored.composePath = tmpFile.Name()
	if restored.projectDir == "" {
		restored.projectDir = filepath.Dir(run.composePath)
	}
	restored.extraComposeFiles = nil
	return restored, cleanup, nil
}
