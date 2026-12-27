package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/polandy/skipper-cd/internal/metrics"
)

// errRolledBuildInactive marks a rollout stack whose built service compose build would skip, while an up by name starts it.
var errRolledBuildInactive = errors.New("a rolled service built from source sits behind an inactive profile")

// rolloutRefusal is a standing configuration error, not a failed deploy: no hold, no backoff, no pending record (ADR-0040, ADR-0055).
func (d *Deployer) rolloutRefusal(ctx context.Context, run stackRun, state *persistedState) error {
	name := run.stack.Name
	err := d.refuseInactiveRolledBuilds(ctx, run)
	if err == nil {
		d.clearRolloutRefusal(name)
		return nil
	}
	if ctx.Err() != nil {
		return err
	}
	metrics.StackConfigError.WithLabelValues(name).Set(1)
	if d.rolloutErrors.record(name, err.Error()) {
		d.emitDeployFailure(name, 0, err, changeSet{})
	}
	d.takeRetryRequest(name)
	// An earlier hold keeps its pending record.
	if _, held := state.heldFor(name); !held {
		d.clearPending(name)
	}
	return err
}

// clearRolloutRefusal ends the stack's standing refusal, if any.
func (d *Deployer) clearRolloutRefusal(stack string) {
	if !d.rolloutErrors.clear(stack) {
		return
	}
	metrics.StackConfigError.DeleteLabelValues(stack)
	slog.Info("rollout refusal resolved", "stack", stack)
}

// refuseInactiveRolledBuilds refuses a rolled service that compose reports as not active and as built.
func (d *Deployer) refuseInactiveRolledBuilds(ctx context.Context, run stackRun) error {
	if run.stack.Rollout == nil {
		return nil
	}
	// Compose decides what is active: COMPOSE_PROFILES may come from the environment or an env file.
	out, err := d.composeConfig(ctx, run, "--services")
	if err != nil {
		return err
	}
	active := strings.Fields(string(out))
	var refused []string
	for _, name := range run.stack.Rollout.Services {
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
