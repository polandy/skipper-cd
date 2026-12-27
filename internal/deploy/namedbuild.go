package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

// rememberNamedBuild records what a revert has to undo, for the services that have a container: others must not be started (ADR-0068).
func (d *Deployer) rememberNamedBuild(ctx context.Context, run stackRun, state *persistedState, named []string) {
	containers := d.snapshotContainers(ctx, run)
	ran := slices.DeleteFunc(slices.Clone(named), func(service string) bool { return containers[service] == nil })
	if len(ran) == 0 {
		return
	}
	state.recordNamedBuild(run.stack.Name, ran)
	for _, service := range ran {
		ref := run.effective.Services[service].Image
		if ref == "" {
			continue // a recorded version without build: names an image, so this tag is not one of its own
		}
		id, err := d.imageID(ctx, ref)
		if err != nil {
			slog.Debug("no image to restore on a revert", "stack", run.stack.Name, "image", ref, "err", err)
			continue
		}
		state.recordReplacedImage(run.stack.Name, ref, id)
	}
}

// imageID returns the ID of the local image a reference names.
func (d *Deployer) imageID(ctx context.Context, ref string) (string, error) {
	if d.outputter == nil {
		return "", fmt.Errorf("inspect the image: no command outputter configured")
	}
	out, err := d.outputter.Output(ctx, "", "docker", "image", "inspect", "--format", "{{.Id}}", "--", ref)
	if err != nil {
		return "", fmt.Errorf("inspect the image %q: %w", ref, err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", fmt.Errorf("inspect the image %q: no ID", ref)
	}
	return id, nil
}

// restoreImages points each reference back at the image it named before the failed builds.
func (d *Deployer) restoreImages(ctx context.Context, replaced map[string]string) error {
	for _, ref := range slices.Sorted(maps.Keys(replaced)) {
		if err := d.runner.Run(ctx, "", nil, "docker", "tag", "--", replaced[ref], ref); err != nil {
			return fmt.Errorf("tag the earlier image as %q again: %w", ref, err)
		}
	}
	return nil
}

// upBuiltElsewhere rebuilds the built services that only compose can see: through include: or an override.
func (d *Deployer) upBuiltElsewhere(ctx context.Context, run stackRun, built []string) error {
	read := run.declaredOnly(built)
	unread := slices.DeleteFunc(slices.Clone(built), func(service string) bool { return slices.Contains(read, service) })
	if len(unread) == 0 {
		return nil
	}
	declared, err := d.composeServices(ctx, run)
	if err != nil {
		return err
	}
	// What compose does not declare either is an orphan, which the up removed.
	names := slices.DeleteFunc(unread, func(service string) bool { return !slices.Contains(declared, service) })
	if len(names) == 0 {
		return nil
	}
	return d.runDockerCompose(ctx, run, slices.Concat([]string{"up", "-d", "--no-deps", "--build", "--"}, names)...)
}

// composeServices returns every service compose reads from the stack's files, whatever its profiles.
func (d *Deployer) composeServices(ctx context.Context, run stackRun) ([]string, error) {
	if d.outputter == nil {
		return nil, fmt.Errorf("list the services: no command outputter configured")
	}
	dir, env, argv, err := d.composeCommand(run, "--profile", "*", "config", "--services")
	if err != nil {
		return nil, err
	}
	out, err := d.outputter.OutputEnv(ctx, dir, env, "docker", argv...)
	if err != nil {
		return nil, fmt.Errorf("list the services: %w", err)
	}
	return strings.Fields(string(out)), nil
}
