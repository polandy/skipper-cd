package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/command"
)

// rememberNamedBuild records what a revert has to undo: the tags the builds move, and which of the services to start again, those with a container (ADR-0068).
func (d *Deployer) rememberNamedBuild(ctx context.Context, run stackRun, state *persistedState, named []string) error {
	if len(named) == 0 {
		return nil
	}
	containers, err := d.listContainers(ctx, run)
	if err != nil {
		return fmt.Errorf("list the containers before the build: %w", err)
	}
	services, err := d.composeServices(ctx, run, named)
	if err != nil {
		return err
	}
	for _, service := range named {
		ref := services[service].Image
		// A generated name is no tag of a version without build:, and docker tag cannot write a digest.
		if ref == "" || strings.Contains(ref, "@") {
			continue
		}
		id, err := d.imageID(ctx, ref)
		if isDockerError(err, noSuchImage) {
			continue
		}
		if err != nil {
			return err
		}
		state.recordReplacedImage(run.stack.Name, ref, id)
	}
	ran := slices.DeleteFunc(slices.Clone(named), func(service string) bool { return containers[service] == nil })
	if len(ran) > 0 {
		state.recordNamedBuild(run.stack.Name, ran)
	}
	return nil
}

// imageID returns the ID of the local image a reference names.
func (d *Deployer) imageID(ctx context.Context, ref string) (string, error) {
	if d.outputter == nil {
		return "", fmt.Errorf("inspect the image: no command outputter configured")
	}
	out, err := d.outputter.Output(command.WithQuietStderr(ctx), "", "docker", "image", "inspect", "--format", "{{.Id}}", "--", ref)
	if err != nil {
		return "", fmt.Errorf("inspect the image %q: %w", ref, err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", fmt.Errorf("inspect the image %q: no ID", ref)
	}
	return id, nil
}

// What docker says on stderr for a name it does not know.
const (
	noSuchImage   = "no such image"
	noSuchService = "no such service"
)

// isDockerError reports whether a failed command's stderr contains what.
func isDockerError(err error, what string) bool {
	return err != nil && strings.Contains(strings.ToLower(strings.Join(command.StderrTail(err), "\n")), what)
}

// restoreImages points each reference back at the image it named before the failed builds.
func (d *Deployer) restoreImages(ctx context.Context, run stackRun, replaced map[string]string, built []string) error {
	for _, ref := range slices.Sorted(maps.Keys(replaced)) {
		err := d.runner.Run(ctx, "", nil, "docker", "tag", "--", replaced[ref], ref)
		if err == nil {
			continue
		}
		if isDockerError(err, noSuchImage) {
			builds, readErr := d.buildsImage(ctx, run, ref, built)
			if readErr != nil {
				return readErr
			}
			if builds {
				slog.Warn("the earlier image is gone, the revert builds it again", "stack", run.stack.Name, "image", ref)
				continue
			}
		}
		return fmt.Errorf("tag the earlier image as %q again: %w", ref, err)
	}
	return nil
}

// buildsImage reports whether the version of run builds the image a reference names.
func (d *Deployer) buildsImage(ctx context.Context, run stackRun, ref string, built []string) (bool, error) {
	names := slices.Clone(built)
	if run.effective != nil {
		for name, service := range run.effective.Services {
			if service.Build != nil {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	services, err := d.composeServices(ctx, run, slices.Compact(names))
	if err != nil {
		return false, err
	}
	for _, service := range services {
		if service.Image == ref && service.Build != nil {
			return true, nil
		}
	}
	return false, nil
}

// upBuiltElsewhere rebuilds the built services that only compose can see: through include: or an override.
func (d *Deployer) upBuiltElsewhere(ctx context.Context, run stackRun, built []string) error {
	read := run.declaredOnly(built)
	unread := slices.DeleteFunc(slices.Clone(built), func(service string) bool { return slices.Contains(read, service) })
	if len(unread) == 0 {
		return nil
	}
	declared, err := d.composeServices(ctx, run, unread)
	if err != nil {
		return err
	}
	// What compose does not declare either is an orphan, which the up removed.
	names := slices.DeleteFunc(unread, func(service string) bool {
		_, known := declared[service]
		return !known
	})
	if len(names) == 0 {
		return nil
	}
	return d.runDockerCompose(ctx, run, slices.Concat([]string{"up", "-d", "--no-deps", "--build", "--"}, names)...)
}

// composeService is what skipper reads of a service from compose config.
type composeService struct {
	Image string `json:"image"`
	Build any    `json:"build"`
}

// composeServices resolves the named services compose declares; naming one enables its own profiles only.
func (d *Deployer) composeServices(ctx context.Context, run stackRun, names []string) (map[string]composeService, error) {
	if d.outputter == nil {
		return nil, fmt.Errorf("read the services: no command outputter configured")
	}
	services := map[string]composeService{}
	for _, name := range names {
		dir, env, argv, err := d.composeCommand(run, "config", "--format", "json", "--", name)
		if err != nil {
			return nil, err
		}
		out, err := d.outputter.OutputEnv(ctx, dir, env, "docker", argv...)
		if isDockerError(err, noSuchService) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read the service %q: %w", name, err)
		}
		var config struct {
			Services map[string]composeService `json:"services"`
		}
		if err := json.Unmarshal(out, &config); err != nil {
			return nil, fmt.Errorf("read the service %q: %w", name, err)
		}
		if service, ok := config.Services[name]; ok {
			services[name] = service
		}
	}
	return services, nil
}
