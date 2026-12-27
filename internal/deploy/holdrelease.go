package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/polandy/skipper-cd/internal/events"
)

// errReleaseConverge wraps a failed converge after a revert (ADR-0068).
var errReleaseConverge = errors.New("converge to the recorded version")

// convergeToRecorded runs one plain up of the recorded version (ADR-0068) and returns what changed and what now runs; built images rebuild without --pull since the held build carries the same tag.
func (d *Deployer) convergeToRecorded(ctx context.Context, prep stackPrep, built []string, replaced map[string]string) ([]events.ServiceImageChange, serviceImageByName, error) {
	run, cleanup, err := prep.run.withClonedBuildContexts(prep.compose)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}
	defer cleanup()
	run.builtByName = built
	if err := d.restoreImages(ctx, run, replaced, built); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}

	before := d.runningImages(ctx, prep.run)
	upArgs := run.upArgs("--remove-orphans")
	if prep.run.effective.hasBuild() || len(built) > 0 {
		upArgs = append(upArgs, "--build")
	}
	if err := d.runWholeUp(ctx, run, upArgs); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}
	if err := d.upBuiltElsewhere(ctx, run, built); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}
	d.stopOnDemandContainers(ctx, run.stack, prep.compose)
	after := d.runningImages(ctx, prep.run)
	changes, _ := runningImageDelta(after, before, prep.compose)
	return changes, after, nil
}

// settleReverted converges a reverted stack to its recorded version and releases its hold, if any; a failed converge changes neither. Reports whether it emitted the terminal event.
func (d *Deployer) settleReverted(ctx context.Context, prep stackPrep, state *persistedState) (emitted bool, err error) {
	name := prep.run.stack.Name
	prep.run.recreateContainers = d.networksChanged(ctx, prep.run, state.possiblyRunningCommits(name))
	changes, running, err := d.convergeToRecorded(ctx, prep, state.NamedBuilds[name], state.ReplacedImages[name])
	if err != nil {
		state.upStarting(name, state.baseCommitFor(name)) // the failed up may have applied it
		d.emitDeployFailure(name, 0, err, changeSet{})
		return true, err
	}
	state.release(name)
	state.forgetNamedBuilds(name)
	state.runsRecordedVersion(name)
	state.recordRunningImages(name, running)
	state.recordBaseline(name, d.readBaseline(ctx, prep.run), d.now())
	if len(changes) == 0 {
		return false, nil
	}
	services := make([]string, len(changes))
	for i, c := range changes {
		services[i] = c.Service
	}
	slog.Info("converged a reverted change to the recorded version", "stack", name, "services", services)
	d.emit(events.StatusSuccess, name, 0, "", changeSet{imageChanges: changes})
	return true, nil
}
