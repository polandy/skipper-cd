package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// errCanaryUnhealthy marks a canary that was removed while the old container kept serving.
var errCanaryUnhealthy = errors.New("canary did not become healthy")

// canaryCleanupTimeout bounds the canary removal that outlives a cancelled run.
const canaryCleanupTimeout = 30 * time.Second

// drainTimeout bounds the removal of an old container once its run is cancelled.
const drainTimeout = 2 * time.Minute

// containerStateCreated is the compose state of a container that never started.
const containerStateCreated = "created"

// defaultRolloutPollInterval is the canary poll pause.
const defaultRolloutPollInterval = 2 * time.Second

// rollout cuts the rollout services over without downtime and recreates the rest in place (ADR-0040); it owns its rollback.
func (d *Deployer) rollout(ctx context.Context, run stackRun, cf *composeFile, state *persistedState) error {
	rc := run.stack.Rollout
	if d.outputter == nil {
		return fmt.Errorf("rollout: no command outputter configured (cannot read container state)")
	}
	if cf == nil {
		return fmt.Errorf("rollout: compose file could not be parsed")
	}
	if err := config.ValidateRolloutServices(rc.Services, &cf.File); err != nil {
		return fmt.Errorf("rollout: %w", err) // nothing touched yet → plain failed, no rollback
	}
	if reason := run.undeclaredServices(cf); reason != "" {
		slog.Warn("rollout: skipper does not know every service of the stack, deploying it in place instead of rolling", "stack", run.stack.Name, "reason", reason)
		if err := d.upInPlace(ctx, run, cf, state); err != nil {
			return err
		}
		return d.awaitRolledInPlace(ctx, run, cf, state)
	}

	rolled := make(map[string]bool, len(rc.Services))
	for _, s := range rc.Services {
		rolled[s] = true
	}

	// Read before upStarting adds this commit.
	uncertain := state.failedVersionMayBeLeft(run.stack.Name)
	ranBefore := state.PossiblyRunning[run.stack.Name]
	before := d.snapshotContainers(ctx, run)
	state.upStarting(run.stack.Name, run.commit)

	// Non-rolled services first, so a canary's dependencies are up.
	nonRolled := cf.servicesExcept(rolled)
	fail := func(switched []string, stage string, cause error) error {
		after := d.snapshotAfterFailure(ctx, run)
		f := rolloutFailure{before: before.withoutCleared(after, rc.Services), after: after, upped: slices.Concat(nonRolled, switched), uncertain: uncertain}
		if errors.Is(cause, errCanaryUnhealthy) && f.after.unchangedSince(f.before) && !uncertain {
			// The old version never stopped serving and nothing else changed, so there is nothing to restore.
			state.upUndone(run.stack.Name, ranBefore)
			metrics.DeployRollbacks.WithLabelValues(run.stack.Name).Inc()
			return fmt.Errorf("%s: %w (%w)%w", stage, cause, ErrRolledBack, errNewVersionMark)
		}
		return d.restoreFailedRollout(ctx, run, cf, state, f, stage, cause)
	}
	if len(nonRolled) > 0 {
		upArgs := append([]string{"up", "-d", "--remove-orphans", "--"}, nonRolled...)
		if err := d.runDockerCompose(ctx, run, upArgs...); err != nil {
			return fail(nil, "docker compose up", err)
		}
		if err := d.awaitReady(ctx, run, nonRolled...); err != nil {
			if errors.Is(err, errStillStarting) {
				state.dropBaseline(run.stack.Name) // the new version is left running
				return stillStartingError(run, err, healthCheckShortfall(run.stack, cf))
			}
			return fail(nil, "health check", err)
		}
	}

	switched, service, err := d.rollServices(ctx, run, rc.Services, d.rolloutTimeout(run.stack, cf))
	if err == nil {
		return nil
	}
	if errors.Is(err, errStillStarting) {
		state.dropBaseline(run.stack.Name) // the canary is left running
		return stillStartingError(run, fmt.Errorf("rollout %q: %w; the canary keeps running beside the old version%s", service, err, switchedNote(switched)), rolloutShortfall(run.stack, cf))
	}
	return fail(switched, fmt.Sprintf("rollout %q", service), err)
}

// awaitRolledInPlace waits for the rollout services after an in-place up, also in a stack without a gate; a decided failure of any service rolls back, before one still starting is held.
func (d *Deployer) awaitRolledInPlace(ctx context.Context, run stackRun, cf *composeFile, state *persistedState) error {
	_, err := d.waitNewHealthy(ctx, run, run.stack.Rollout.Services, nil, "container", d.rolloutTimeout(run.stack, cf))
	if err == nil {
		return nil
	}
	if errors.Is(err, errStillStarting) {
		gateErr := d.awaitReady(ctx, run)
		if gateErr == nil || errors.Is(gateErr, errStillStarting) {
			state.dropBaseline(run.stack.Name) // the new version is left running
			return stillStartingError(run, err, rolloutShortfall(run.stack, cf))
		}
		err = gateErr
	}
	return d.rollBackFailedDeploy(ctx, run, cf, state, "health check", err)
}

// runWholeUp runs an up of the whole stack. A rollout stack's services are named: compose leaves one behind an inactive profile out of an unnamed up.
func (d *Deployer) runWholeUp(ctx context.Context, run stackRun, upArgs []string) error {
	if slices.Contains(upArgs, "--") {
		return d.runDockerCompose(ctx, run, upArgs...)
	}
	// Without a rollout only the services a failed deploy built by name are named.
	names, complete := run.declaredOnly(run.builtByName), false
	if run.stack.Rollout != nil {
		names, complete = run.wholeUpServices()
	}
	if complete && len(names) > 0 {
		return d.runDockerCompose(ctx, run, slices.Concat(upArgs, []string{"--"}, names)...)
	}
	if err := d.runDockerCompose(ctx, run, upArgs...); err != nil || len(names) == 0 {
		return err
	}
	namedArgs := []string{"up", "-d", "--no-deps"}
	if slices.Contains(upArgs, "--build") {
		namedArgs = append(namedArgs, "--build")
	}
	return d.runDockerCompose(ctx, run, slices.Concat(namedArgs, []string{"--"}, names)...)
}

// namedBuildServices returns the rolled services that build; an unnamed build skips those behind an inactive profile.
func (r stackRun) namedBuildServices() []string {
	if r.stack.Rollout == nil {
		return nil
	}
	named := slices.DeleteFunc(slices.Clone(r.stack.Rollout.Services), func(service string) bool {
		return r.effective.Services[service].Build == nil
	})
	slices.Sort(named)
	return named
}

// withBuiltServices returns the run of a converge, which also names the services built by name, whatever rollout says now.
func (r stackRun) withBuiltServices(cf *composeFile, built []string) (stackRun, error) {
	if len(built) == 0 {
		return r, nil
	}
	r.builtByName = built
	if cf == nil {
		return r, fmt.Errorf("%w: %s, the compose file cannot be parsed", errBuiltServiceUnknown, strings.Join(built, ", "))
	}
	declared := r.declaredOnly(built)
	missing := slices.DeleteFunc(slices.Clone(built), func(service string) bool { return slices.Contains(declared, service) })
	// A service the version does not declare at all is an orphan, which the up removes.
	if reason := r.undeclaredServices(cf); len(missing) > 0 && reason != "" {
		return r, fmt.Errorf("%w: %s, since %s; push a change of the stack to deploy it", errBuiltServiceUnknown, strings.Join(missing, ", "), reason)
	}
	return r, nil
}

// declaredOnly filters services to those the compose files of this version declare and a restore does not leave alone.
func (r stackRun) declaredOnly(services []string) []string {
	if len(services) == 0 {
		return nil
	}
	declared := map[string]bool{}
	for _, path := range append([]string{r.composePath}, r.extraComposeFiles...) {
		cf, err := parseComposeFile(path)
		if err != nil {
			slog.Warn("rollout: cannot tell which services this version has, not naming those of the unreadable file", "stack", r.stack.Name, "err", err)
			continue
		}
		for service := range cf.Services {
			declared[service] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(services), func(service string) bool {
		return !declared[service] || r.untouched[service]
	})
}

// wholeUpServices returns the services a whole up names, without the untouched ones, and whether the stack has no others.
func (r stackRun) wholeUpServices() (names []string, complete bool) {
	services := map[string]bool{}
	cf, err := parseComposeFile(r.composePath)
	if err != nil {
		slog.Warn("rollout: cannot tell which services this version has, not naming those of the unreadable file", "stack", r.stack.Name, "err", err)
		complete = false
	} else {
		complete = r.undeclaredServices(cf) == ""
		for service := range cf.Services {
			services[service] = true
		}
	}
	for _, path := range r.extraComposeFiles {
		extra, err := parseComposeFile(path)
		if err != nil {
			slog.Warn("rollout: cannot tell which services this version has, not naming those of the unreadable file", "stack", r.stack.Name, "err", err)
			complete = false
			continue
		}
		complete = complete && len(extra.Include) == 0
		for service := range extra.Services {
			if !services[service] {
				complete = false
				// A rolled or built service is named wherever it is declared.
				services[service] = slices.Contains(r.stack.Rollout.Services, service) || slices.Contains(r.builtByName, service)
			}
		}
	}
	for service, named := range services {
		if named && !r.untouched[service] {
			names = append(names, service)
		}
	}
	slices.Sort(names)
	return names, complete
}

// undeclaredServices says why the stack may have services its compose file does not name, "" when it names them all.
func (r stackRun) undeclaredServices(cf *composeFile) string {
	if len(cf.Include) > 0 {
		return "the compose file uses include:"
	}
	if r.projectDir != "" || len(r.extraComposeFiles) > 0 {
		return "" // compose gets -f, so it loads no override
	}
	for _, path := range overridePaths(filepath.Dir(r.composePath)) {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		override, err := parseComposeFile(path)
		if err != nil {
			return fmt.Sprintf("%s cannot be read: %v", filepath.Base(path), err)
		}
		if len(override.Include) > 0 {
			return filepath.Base(path) + " uses include:"
		}
		for _, service := range override.servicesExcept(nil) {
			if _, declared := cf.Services[service]; !declared {
				return fmt.Sprintf("%s adds the service %q", filepath.Base(path), service)
			}
		}
		return ""
	}
	return ""
}

// switchedNote names the services already cut over to the new version, "" for none.
func switchedNote(switched []string) string {
	if len(switched) == 0 {
		return ""
	}
	return "; services already switched to the new version: " + strings.Join(switched, ", ")
}

// rollServices rolls services in order, stopping at the first failure, and returns the services already switched; the indicator clears before a rollback.
func (d *Deployer) rollServices(ctx context.Context, run stackRun, services []string, timeout time.Duration) (switched []string, failed string, err error) {
	defer d.publishRolloutRun(RolloutRun{})
	for i, service := range services {
		d.publishRolloutRun(RolloutRun{Stack: run.stack.Name, Service: service, Index: i + 1, Total: len(services)})
		if err := d.rollService(ctx, run, service, timeout); err != nil {
			return switched, service, err
		}
		switched = append(switched, service)
	}
	return switched, "", nil
}

// rollService starts a canary, waits healthy, drains the old; an unhealthy canary is removed, one still starting at timeout is kept (errStillStarting).
func (d *Deployer) rollService(ctx context.Context, run stackRun, service string, timeout time.Duration) error {
	listed, err := d.serviceContainers(ctx, run, service)
	if err != nil {
		return fmt.Errorf("list containers for %q: %w", service, err)
	}
	old, stopped := splitStopped(listed)
	oldIDs := containerIDSet(old)

	if len(oldIDs) == 0 {
		// Nothing is serving yet — a plain up has no gap to avoid.
		slog.Info("rollout: first deploy of service, plain up", "stack", run.stack.Name, "service", service)
		return d.runDockerCompose(ctx, run, "up", "-d", "--remove-orphans", "--no-deps", "--", service)
	}

	// Compose would start a stopped container, an old version included, before it creates the canary.
	for id := range containerIDSet(stopped) {
		if err := d.runner.Run(ctx, "", nil, "docker", "rm", "--", id); err != nil {
			return fmt.Errorf("remove stopped container %s of %q: %w", id, service, withFailureCause(err))
		}
	}

	slog.Info("rollout: starting canary alongside running version", "stack", run.stack.Name, "service", service, "replicas", len(oldIDs))
	scale := fmt.Sprintf("%s=%d", service, len(oldIDs)+1)
	if err := d.runDockerCompose(ctx, run, "up", "-d", "--remove-orphans", "--no-deps", "--no-recreate", "--scale", scale, "--", service); err != nil {
		d.cleanupCanary(ctx, run, service, oldIDs)
		return fmt.Errorf("start canary for %q: %w", service, err)
	}

	newIDs, err := d.waitCanaryHealthy(ctx, run, service, oldIDs, timeout)
	if errors.Is(err, errStillStarting) {
		slog.Warn("rollout: canary still starting at the timeout, keeping it beside the old version", "stack", run.stack.Name, "service", service, "err", err)
		return fmt.Errorf("%q: %w", service, err)
	}
	if err != nil {
		slog.Warn("rollout: canary not healthy, removing it and keeping the old version", "stack", run.stack.Name, "service", service, "err", err)
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), canaryCleanupTimeout)
		d.removeContainers(cleanupCtx, run, newIDs)
		cancel()
		return fmt.Errorf("%q: %w: %w", service, err, errCanaryUnhealthy)
	}

	// Let the proxy route to the canary before the old container goes: healthy is not yet served. On shutdown, drain anyway.
	if delay := d.drainDelay(run.stack); delay > 0 {
		slog.Info("rollout: canary healthy, waiting before draining old version", "stack", run.stack.Name, "service", service, "drain", delay)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}

	slog.Info("rollout: draining old version", "stack", run.stack.Name, "service", service)
	drainCtx, cancel := drainContext(ctx)
	defer cancel()
	d.removeContainers(drainCtx, run, keysOf(oldIDs))
	return nil
}

// drainContext outlives a cancelled run by drainTimeout; while the run lives it has no limit, so a long stop grace period holds.
func drainContext(ctx context.Context) (context.Context, context.CancelFunc) {
	drainCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-drainCtx.Done():
		case <-time.After(drainTimeout):
			cancel()
		}
	})
	return drainCtx, func() { stop(); cancel() }
}

// splitStopped separates the containers that serve from those compose would have to start.
func splitStopped(cs []containerLine) (live, stopped []containerLine) {
	for _, c := range cs {
		switch strings.ToLower(c.State) {
		case containerStateCreated, containerStateExited, containerStateDead:
			stopped = append(stopped, c)
		default:
			live = append(live, c)
		}
	}
	return live, stopped
}

// waitCanaryHealthy waits for the containers beside oldIDs, returning the canary IDs it saw for cleanup (ADR-0072).
func (d *Deployer) waitCanaryHealthy(ctx context.Context, run stackRun, service string, oldIDs map[string]bool, timeout time.Duration) ([]string, error) {
	return d.waitNewHealthy(ctx, run, []string{service}, oldIDs, "canary", timeout)
}

// healthWait is the last verdict on one service's new containers; a docker read error keeps it.
type healthWait struct {
	service  string
	ids      []string
	healthy  bool
	starting bool
	lastErr  error // why the service is not healthy yet
}

// observe judges one listing of the new containers; an error is a decided failure.
func (w *healthWait) observe(created []containerLine) error {
	w.ids = newContainerIDs(created, nil)
	w.healthy, w.starting = allHealthy(created), false
	if w.healthy {
		return nil
	}
	waiting, failure := readinessOf(created)
	if failure != nil {
		return failure
	}
	if w.starting = waiting != ""; w.starting {
		w.lastErr = errors.New(waiting)
	}
	return nil
}

// waitNewHealthy polls the services together until each has containers not in oldIDs and all of them are healthy, returning their IDs; noun names them in errors.
func (d *Deployer) waitNewHealthy(ctx context.Context, run stackRun, services []string, oldIDs map[string]bool, noun string, timeout time.Duration) ([]string, error) {
	deadline := d.now().Add(timeout)
	interval := d.rolloutPollInterval
	if interval <= 0 {
		interval = defaultRolloutPollInterval
	}

	waits := make([]healthWait, len(services))
	for i, service := range services {
		waits[i] = healthWait{service: service, lastErr: fmt.Errorf("no %s appeared", noun)}
	}
	for {
		for i := range waits {
			w := &waits[i]
			current, err := d.serviceContainers(ctx, run, w.service)
			if err != nil {
				w.lastErr = err
				continue
			}
			if failure := w.observe(canaries(current, oldIDs)); failure != nil {
				return newIDsOf(waits), fmt.Errorf("%s for %q failed: %w", noun, w.service, failure)
			}
		}
		open := firstOpen(waits)
		if open == nil {
			return newIDsOf(waits), nil
		}
		if !d.now().Before(deadline) {
			if open.starting {
				return newIDsOf(waits), fmt.Errorf("%s for %q %w after %s (%w)", noun, open.service, errStillStarting, timeout, open.lastErr)
			}
			return newIDsOf(waits), fmt.Errorf("%s for %q did not become healthy within %s: %w", noun, open.service, timeout, open.lastErr)
		}
		select {
		case <-ctx.Done():
			return newIDsOf(waits), fmt.Errorf("%s for %q: %w", noun, open.service, ctx.Err())
		case <-time.After(interval):
		}
	}
}

// firstOpen returns the wait that decides a timeout: one not even starting before one still starting, nil when all are healthy.
func firstOpen(waits []healthWait) *healthWait {
	var starting *healthWait
	for i := range waits {
		w := &waits[i]
		if w.healthy {
			continue
		}
		if !w.starting {
			return w
		}
		if starting == nil {
			starting = w
		}
	}
	return starting
}

// newIDsOf returns the IDs of every new container the waits saw.
func newIDsOf(waits []healthWait) []string {
	var ids []string
	for _, w := range waits {
		ids = append(ids, w.ids...)
	}
	return ids
}

// canaries returns the lines of containers not in oldIDs.
func canaries(cs []containerLine, oldIDs map[string]bool) []containerLine {
	var out []containerLine
	for _, c := range cs {
		if !oldIDs[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

// cleanupCanary removes, best-effort, any container of the service not in oldIDs, when starting the canary errored.
func (d *Deployer) cleanupCanary(ctx context.Context, run stackRun, service string, oldIDs map[string]bool) {
	// Runs on shutdown too: a cancelled ctx must not leave the extra container behind.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), canaryCleanupTimeout)
	defer cancel()
	current, err := d.serviceContainers(ctx, run, service)
	if err != nil {
		slog.Warn("rollout: could not list containers for canary cleanup", "stack", run.stack.Name, "service", service, "err", err)
		return
	}
	d.removeContainers(ctx, run, newContainerIDs(current, oldIDs))
}

// serviceContainers reads one service's containers, stopped ones included and one-off ones left out.
func (d *Deployer) serviceContainers(ctx context.Context, run stackRun, service string) ([]containerLine, error) {
	lines, err := composeJSONRead[containerLine](ctx, d, run, "ps", "--format", "json", "--all", "--", service)
	if err != nil {
		return nil, fmt.Errorf("read compose ps for service %s: %w", service, err)
	}
	// Defensive: compose already filters by the service arg.
	out2 := make([]containerLine, 0, len(lines))
	for _, l := range lines {
		if (l.Service == "" || l.Service == service) && !l.isOneOff() {
			out2 = append(out2, l)
		}
	}
	return out2, nil
}

// removeContainers stops and removes the containers best-effort; a failure is logged, not fatal.
func (d *Deployer) removeContainers(ctx context.Context, run stackRun, ids []string) {
	for _, id := range ids {
		if id == "" {
			continue
		}
		if err := d.runner.Run(ctx, "", nil, "docker", "stop", "--", id); err != nil {
			slog.Warn("rollout: could not stop container", "stack", run.stack.Name, "id", id, "err", err)
		}
		if err := d.runner.Run(ctx, "", nil, "docker", "rm", "--", id); err != nil {
			slog.Warn("rollout: could not remove container", "stack", run.stack.Name, "id", id, "err", err)
		}
	}
}

// drainDelay is the wait before draining the old container; Config.RolloutDrainOverride wins.
func (d *Deployer) drainDelay(stack config.Stack) time.Duration {
	if d.rolloutDrainOverride > 0 {
		return d.rolloutDrainOverride
	}
	return time.Duration(stack.Rollout.DrainSeconds) * time.Second
}

// rolloutTimeout is rollout.health_timeout_seconds, else the gate timeout, else the healthcheck budget; Config.RolloutTimeoutOverride wins.
func (d *Deployer) rolloutTimeout(stack config.Stack, cf *composeFile) time.Duration {
	if d.rolloutTimeoutOverride > 0 {
		return d.rolloutTimeoutOverride
	}
	secs := stack.Rollout.HealthTimeoutSeconds
	if secs <= 0 {
		if hc := stack.DeployHealthCheck; hc != nil && hc.TimeoutSeconds > 0 {
			secs = hc.TimeoutSeconds
		} else {
			secs = readinessTimeoutSeconds(0, cf)
		}
	}
	return time.Duration(secs) * time.Second
}

// containerIDSet collects the non-empty container IDs of the given lines.
func containerIDSet(cs []containerLine) map[string]bool {
	set := make(map[string]bool, len(cs))
	for _, c := range cs {
		if c.ID != "" {
			set[c.ID] = true
		}
	}
	return set
}

// newContainerIDs returns the canaries: containers not in oldIDs.
func newContainerIDs(cs []containerLine, oldIDs map[string]bool) []string {
	var ids []string
	for _, c := range cs {
		if c.ID != "" && !oldIDs[c.ID] {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// allHealthy reports whether there is a container and every one is healthy.
func allHealthy(cs []containerLine) bool {
	return len(cs) > 0 && !slices.ContainsFunc(cs, func(c containerLine) bool { return !strings.EqualFold(c.Health, containerHealthy) })
}

// keysOf returns the keys of a set in no particular order.
func keysOf(set map[string]bool) []string {
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	return ids
}
