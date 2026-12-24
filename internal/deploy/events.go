// Deploy events: emission, the change context they carry, and repo-relative paths for display.

package deploy

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// changeSet carries the changed tracked files and their git context; the zero value means no change context.
type changeSet struct {
	files        []string
	diffs        map[string]string
	commits      []events.CommitInfo
	imageChanges []events.ServiceImageChange
	// fileChanges attributes each changed file to the services it reaches (ADR-0059).
	fileChanges []events.FileChange
	// healthGated marks a deploy run under an effective deploy_health_check, so a success says verified healthy.
	healthGated bool
	// readFailed marks diffs or commits that git could not deliver.
	readFailed bool
}

// collectChange gathers diffs and commits since lastDeployedCommit; env-file diffs carry keys only.
func (d *Deployer) collectChange(ctx context.Context, changedFiles []string, lastDeployedCommit string, envFiles map[string]bool) changeSet {
	diffs, diffsFailed := d.collectDiffs(ctx, changedFiles, lastDeployedCommit, envFiles)
	commits, commitsFailed := d.collectCommits(ctx, changedFiles, lastDeployedCommit)
	return changeSet{files: changedFiles, diffs: diffs, commits: commits, readFailed: diffsFailed || commitsFailed}
}

// runRef names the run an event belongs to; the zero value is an event outside a run.
type runRef struct {
	id   int64  // start in Unix milliseconds
	head string // the clone's HEAD
}

// beginRun starts the run every event carries until endRun; the caller holds d.mu.
func (d *Deployer) beginRun(ctx context.Context) {
	id := max(d.now().UnixMilli(), d.lastRunID+1)
	d.lastRunID = id
	d.run = runRef{id: id, head: d.headCommit(ctx)}
}

func (d *Deployer) endRun() { d.run = runRef{} }

// emit sends an event of the current run; the caller holds d.mu.
func (d *Deployer) emit(status events.Status, stack string, duration time.Duration, errMsg string, cs changeSet) int64 {
	return d.emitFor(d.run, status, stack, duration, errMsg, cs)
}

// emitFor sends a deploy event of run to the sink and returns its ID, 0 without a sink.
func (d *Deployer) emitFor(run runRef, status events.Status, stack string, duration time.Duration, errMsg string, cs changeSet) int64 {
	if d.eventSink == nil {
		return 0
	}
	id := d.nextEventID.Add(1)
	e := events.DeployEvent{
		ID:           id,
		Timestamp:    time.Now(),
		Stack:        stack,
		Status:       status,
		DurationMs:   duration.Milliseconds(),
		Error:        d.secrets.Text(errMsg),
		ChangedFiles: d.repoRelativePaths(cs.files),
		Diffs:        d.publishedDiffs(cs.diffs),
		Commits:      cs.commits,
		ImageChanges: cs.imageChanges,
		FileChanges:  cs.fileChanges,
		HealthGated:  cs.healthGated,
		Run:          run.id,
		Head:         run.head,
	}
	if status == events.StatusSuccess {
		e.FollowsRollback, e.RollbackEventID = d.followsRollback(stack)
	}
	d.eventSink(e)
	return id
}

// followsRollback reports whether a success retries a rollback, and that rollback's event ID; it runs before any sink records the success.
func (d *Deployer) followsRollback(stack string) (bool, int64) {
	if d.lastOutcome == nil {
		return false, 0
	}
	status, eventID, ok := d.lastOutcome(stack)
	if !ok || (status != events.StatusRolledBack && status != events.StatusRolledBackUnhealthy) {
		return false, 0
	}
	return true, eventID
}

// emitDeployFailure counts the error and emits failed, rolled_back or rolled_back_unhealthy with the change set the deploy was applying.
func (d *Deployer) emitDeployFailure(stack string, duration time.Duration, err error, cs changeSet) {
	metrics.DeployErrors.WithLabelValues(stack).Inc()
	status := failureStatus(err)
	switch status {
	case events.StatusRolledBackUnhealthy:
		slog.Error("deploy failed, rollback ran but stack is still unhealthy", "stack", stack, "err", err)
	case events.StatusRolledBack:
		slog.Warn("deploy failed but rolled back", "stack", stack, "err", err)
	default:
		slog.Error("deploy failed", "stack", stack, "err", err)
	}
	d.emit(status, stack, duration, err.Error(), cs)
}

// failureStatus maps a deploy error to its terminal event status.
func failureStatus(err error) events.Status {
	switch {
	case errors.Is(err, ErrRollbackUnhealthy):
		return events.StatusRolledBackUnhealthy
	case errors.Is(err, ErrRolledBack):
		return events.StatusRolledBack
	default:
		return events.StatusFailed
	}
}

// RelToDir returns path relative to dir and whether it lies inside it; an empty dir never matches.
func RelToDir(repoDir, path string) (string, bool) {
	if repoDir == "" {
		return "", false
	}
	rel, err := filepath.Rel(repoDir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// insideRepo reports whether path is inside the clone, to keep out-of-repo files out of git lookups; without a repo dir everything is inside.
func (d *Deployer) insideRepo(path string) bool {
	if d.repoDir == "" {
		return true
	}
	_, inside := RelToDir(d.repoDir, path)
	return inside
}

// repoRelative shortens a path under the clone for display; other paths are returned unchanged.
func (d *Deployer) repoRelative(path string) string {
	if rel, inside := RelToDir(d.repoDir, path); inside {
		return rel
	}
	return path
}

// repoRelativePaths returns a repo-relative copy of files; nil in, nil out.
func (d *Deployer) repoRelativePaths(files []string) []string {
	if files == nil {
		return nil
	}
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = d.repoRelative(f)
	}
	return out
}

// publishedDiffs re-keys diffs to repo-relative paths and masks secrets; nil in, nil out.
func (d *Deployer) publishedDiffs(diffs map[string]string) map[string]string {
	if diffs == nil {
		return nil
	}
	out := make(map[string]string, len(diffs))
	for path, diff := range diffs {
		out[d.repoRelative(path)] = d.secrets.Text(diff)
	}
	return out
}

// EmitHealed records that self-heal restored a stack (ADR-0029); a heal carries only the drift that triggered it.
func (d *Deployer) EmitHealed(stack string, duration time.Duration, drift []events.DriftedService) {
	if d.eventSink == nil {
		return
	}
	d.eventSink(events.DeployEvent{
		ID:         d.nextEventID.Add(1),
		Timestamp:  time.Now(),
		Stack:      stack,
		Status:     events.StatusHealed,
		DurationMs: duration.Milliseconds(),
		HealDrift:  drift,
	})
}

// EmitHealExhausted records that self-heal gave up on a stack (ADR-0029), through the deploy event pipeline.
func (d *Deployer) EmitHealExhausted(stack string) {
	metrics.DeployErrors.WithLabelValues(stack).Inc()
	d.emitFor(runRef{}, events.StatusHealExhausted, stack, 0, "self-heal exhausted: still unhealthy after repeated corrective redeploys", changeSet{})
}

const (
	maxDiffPerFile = 10 * 1024 // 10 KB per file
	maxDiffTotal   = 50 * 1024 // 50 KB total per event
)

// collectDiffs returns file→diff for changed files inside the repo, secrets masked, large diffs truncated, and whether a read failed; nil without a commit reader or base.
func (d *Deployer) collectDiffs(ctx context.Context, changedFilePaths []string, lastDeployedCommit string, envFiles map[string]bool) (diffs map[string]string, failed bool) {
	if d.commitReader == nil || lastDeployedCommit == "" {
		return nil, false
	}
	result := make(map[string]string)
	totalSize := 0
	for _, filePath := range changedFilePaths {
		if !d.insideRepo(filePath) {
			continue
		}
		diff, err := d.commitReader.DiffSinceCommit(ctx, lastDeployedCommit, filePath)
		if err != nil {
			slog.Warn("could not compute diff", "file", filePath, "err", err)
			failed = true
			continue
		}
		if diff == "" {
			continue
		}
		src := diffSources{before: d.sourceAt(ctx, lastDeployedCommit, filePath), after: d.sourceAt(ctx, "HEAD", filePath)}
		diff = maskDiff(diff, envFiles[filePath], src)
		if len(diff) > maxDiffPerFile {
			diff = diff[:maxDiffPerFile] + "\n... (truncated)"
		}
		// The diff rides along for the console, which cannot fetch it like the UI (ADR-0042).
		slog.Info("file changed", "file", d.repoRelative(filePath), "diff", diff)
		if totalSize+len(diff) > maxDiffTotal {
			remaining := maxDiffTotal - totalSize
			if remaining > 0 {
				diff = diff[:remaining] + "\n... (truncated)"
			} else {
				break
			}
		}
		result[filePath] = diff
		totalSize += len(diff)
	}
	if len(result) == 0 {
		return nil, failed
	}
	return result, failed
}

// sourceAt returns a diffed file's content at commit; nil when unreadable, as for an added or deleted file.
func (d *Deployer) sourceAt(ctx context.Context, commit, filePath string) []byte {
	content, err := d.commitReader.FileAtCommit(ctx, commit, filePath)
	if err != nil {
		slog.Debug("no file content to mask the diff against", "file", d.repoRelative(filePath), "commit", commit, "err", err)
		return nil
	}
	return content
}

// collectCommits returns the commits since lastDeployedCommit that touched the changed files, and whether the read failed; nil under the same conditions as collectDiffs.
func (d *Deployer) collectCommits(ctx context.Context, changedFilePaths []string, lastDeployedCommit string) ([]events.CommitInfo, bool) {
	if d.commitReader == nil || lastDeployedCommit == "" {
		return nil, false
	}
	repoFiles := make([]string, 0, len(changedFilePaths))
	for _, filePath := range changedFilePaths {
		if !d.insideRepo(filePath) {
			continue
		}
		repoFiles = append(repoFiles, filePath)
	}
	if len(repoFiles) == 0 {
		return nil, false
	}
	commits, err := d.commitReader.CommitsSinceCommit(ctx, lastDeployedCommit, repoFiles)
	if err != nil {
		slog.Warn("could not read commit metadata", "err", err)
		return nil, true
	}
	return commits, false
}
