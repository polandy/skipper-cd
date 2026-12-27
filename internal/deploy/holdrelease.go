package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/events"
)

// errReleaseConverge wraps a failed converge after a revert (ADR-0068).
var errReleaseConverge = errors.New("converge to the recorded version")

// convergeToRecorded runs one plain up of the recorded version (ADR-0068) and returns what changed and what now runs; built images rebuild without --pull since the held build carries the same tag.
func (d *Deployer) convergeToRecorded(ctx context.Context, prep stackPrep) ([]events.ServiceImageChange, serviceImageByName, error) {
	run, cleanup, err := prep.run.withClonedBuildContexts(prep.compose)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}
	defer cleanup()

	if run.alsoNamed, err = d.leftOutServices(ctx, run); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}
	before := d.runningImages(ctx, prep.run)
	upArgs := run.upArgs("--remove-orphans")
	if prep.run.effective.hasBuild() {
		upArgs = append(upArgs, "--build")
	}
	if err := d.runWholeUp(ctx, run, upArgs); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errReleaseConverge, err)
	}
	d.stopOnDemandContainers(ctx, run.stack, prep.compose)
	after := d.runningImages(ctx, prep.run)
	changes, _ := runningImageDelta(after, before, prep.compose)
	return changes, after, nil
}

// leftOutServices returns the services with a container that an unnamed up leaves out, being behind an inactive profile (ADR-0068).
func (d *Deployer) leftOutServices(ctx context.Context, run stackRun) ([]string, error) {
	declared, err := d.composeServices(ctx, run, "--profile", "*")
	if err != nil {
		return nil, err
	}
	active, err := d.composeServices(ctx, run)
	if err != nil {
		return nil, err
	}
	leftOut := slices.DeleteFunc(declared, func(service string) bool { return slices.Contains(active, service) })
	if len(leftOut) == 0 {
		return nil, nil
	}
	containers, err := d.listContainers(ctx, run)
	if err != nil {
		return nil, fmt.Errorf("list the containers: %w", err)
	}
	return slices.DeleteFunc(leftOut, func(service string) bool { return containers[service] == nil }), nil
}

// composeServices returns the service names compose reads from the stack's files, of the active profiles unless the flags say otherwise.
func (d *Deployer) composeServices(ctx context.Context, run stackRun, flags ...string) ([]string, error) {
	if d.outputter == nil {
		return nil, fmt.Errorf("list the services: no command outputter configured")
	}
	dir, env, argv, err := d.composeCommand(run, append(flags, "config", "--services")...)
	if err != nil {
		return nil, err
	}
	out, err := d.outputter.OutputEnv(ctx, dir, env, "docker", argv...)
	if err != nil {
		return nil, fmt.Errorf("list the services: %w", err)
	}
	return strings.Fields(string(out)), nil
}

// settleReverted converges a reverted stack to its recorded version and releases its hold, if any; a failed converge changes neither. Reports whether it emitted the terminal event.
func (d *Deployer) settleReverted(ctx context.Context, prep stackPrep, state *persistedState) (emitted bool, err error) {
	name := prep.run.stack.Name
	prep.run.recreateContainers = d.networksChanged(ctx, prep.run, state.possiblyRunningCommits(name))
	changes, running, err := d.convergeToRecorded(ctx, prep)
	if err != nil {
		state.upStarting(name, state.baseCommitFor(name)) // the failed up may have applied it
		d.emitDeployFailure(name, 0, err, changeSet{})
		return true, err
	}
	state.release(name)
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
