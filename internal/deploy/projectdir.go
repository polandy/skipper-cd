// The project_directory checkout: fast-forwarded before the stack phase, since relative bind mounts resolve there, not in the clone (ADR-0060).

package deploy

import (
	"context"
	"log/slog"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// ProjectDirStateKey is the reserved event key of the project_directory fast-forward.
const ProjectDirStateKey = config.ReservedProjectDirStackName

// ProjectDirSyncer fast-forwards the project_directory checkout; nil disables the phase.
type ProjectDirSyncer interface {
	// FastForward advances onto upstream and returns from/to (equal when current); it refuses rather than repairs.
	FastForward(ctx context.Context) (from, to string, err error)
	// Dir names the checkout, for log lines.
	Dir() string
}

// syncProjectDirectory fast-forwards before any deploy, since a recreated container reads its mounts at start (ADR-0060).
// Skipped under a global pause: this tree is mounted by running containers. A refusal is reported once per message, never aborts (ADR-0055).
func (d *Deployer) syncProjectDirectory(ctx context.Context) {
	if d.projectDirSyncer == nil {
		return
	}
	dir := d.projectDirSyncer.Dir()
	// Global only: the checkout is shared, so no per-stack switch governs it.
	if d.autosync != nil && !d.autosync.GlobalEffective() {
		// Debug: every tick reaches here during a pause the UI already shows.
		slog.Debug("project_directory checkout left alone: autosync is paused globally", "dir", dir)
		return
	}
	from, to, err := d.projectDirSyncer.FastForward(ctx)
	if err != nil {
		metrics.ProjectDirSyncError.Set(1)
		slog.Error("could not fast-forward the project_directory checkout; stacks deploy against the content it has now", "dir", dir, "err", err)
		if d.projectDirErrors.record(ProjectDirStateKey, err.Error()) {
			d.emit(events.StatusFailed, ProjectDirStateKey, 0, err.Error(), changeSet{})
		}
		d.publishStanding()
		return
	}
	metrics.ProjectDirSyncError.Set(0)
	if d.projectDirErrors.clear(ProjectDirStateKey) {
		slog.Info("the project_directory checkout fast-forwards again", "dir", dir)
		d.publishStanding()
	}
	if from == to {
		// Debug: every tick reaches here.
		slog.Debug("project_directory checkout already current", "dir", dir, "commit", from)
		return
	}
	slog.Info("fast-forwarded the project_directory checkout", "dir", dir, "from", from, "to", to)
}
