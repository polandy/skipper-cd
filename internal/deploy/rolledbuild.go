package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// errRolledBuildInactive marks a rollout stack whose built service compose build would skip, while an up by name starts it.
var errRolledBuildInactive = errors.New("a rolled service built from source sits behind an inactive profile")

// refuseInactiveRolledBuilds fails the deploy before anything is built or changed (ADR-0040).
func (d *Deployer) refuseInactiveRolledBuilds(ctx context.Context, run stackRun) error {
	if run.stack.Rollout == nil || run.effective == nil {
		return nil
	}
	built := slices.DeleteFunc(slices.Clone(run.stack.Rollout.Services), func(name string) bool {
		service, ok := run.effective.Services[name]
		return !ok || service.Build == nil && service.Extends == nil
	})
	if len(built) == 0 {
		return nil
	}
	// Compose decides what is active: COMPOSE_PROFILES may come from the environment or an env file.
	out, err := d.composeConfig(ctx, run, "--services")
	if err != nil {
		return err
	}
	active := strings.Fields(string(out))
	var refused []string
	for _, name := range built {
		if slices.Contains(active, name) {
			continue
		}
		profiles, builds, err := d.inactiveService(ctx, run, name)
		if err != nil {
			return err
		}
		if builds {
			refused = append(refused, fmt.Sprintf("%q (profile %s)", name, strings.Join(profiles, ", ")))
		}
	}
	if len(refused) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s; set COMPOSE_PROFILES in env_files to activate the profile, or remove profiles: from the service",
		errRolledBuildInactive, strings.Join(refused, ", "))
}

// inactiveService reads a service's quoted profiles and whether it builds; naming it enables its profiles.
func (d *Deployer) inactiveService(ctx context.Context, run stackRun, name string) (profiles []string, builds bool, err error) {
	out, err := d.composeConfig(ctx, run, "--format", "json", "--", name)
	if err != nil {
		return nil, false, err
	}
	var config struct {
		Services map[string]struct {
			Profiles []string `json:"profiles"`
			Build    any      `json:"build"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &config); err != nil {
		return nil, false, fmt.Errorf("read the profiles of service %q: %w", name, err)
	}
	service := config.Services[name]
	for _, profile := range service.Profiles {
		profiles = append(profiles, strconv.Quote(profile))
	}
	return profiles, service.Build != nil, nil
}

// composeConfig returns what docker compose config prints for the run.
func (d *Deployer) composeConfig(ctx context.Context, run stackRun, args ...string) ([]byte, error) {
	if d.outputter == nil {
		return nil, fmt.Errorf("read the profiles: no command outputter configured")
	}
	dir, env, argv, err := d.composeCommand(run, append([]string{"config"}, args...)...)
	if err != nil {
		return nil, err
	}
	out, err := d.outputter.OutputEnv(ctx, dir, env, "docker", argv...)
	if err != nil {
		return nil, fmt.Errorf("read the profiles: %w", withFailureCause(err))
	}
	return out, nil
}
