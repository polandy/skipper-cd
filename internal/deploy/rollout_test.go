package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// --- test fixtures -----------------------------------------------------------

// rolloutCompose has a rollable web (no host ports, healthcheck) and a never-rolled db (no healthcheck).
const rolloutCompose = `services:
  web:
    image: nginx:1.25
    healthcheck:
      test: ["CMD", "true"]
  db:
    image: postgres:16
`

// rolloutSetup returns a one-stack Deployer whose runner also serves `docker compose ps`, plus the stackRun.
func rolloutSetup(t *testing.T, composeYAML string, opts ...func(*Config)) (*Deployer, *recordingRunner, stackRun) {
	t.Helper()
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "app")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), composeYAML)

	runner := &recordingRunner{}
	cfg := Config{
		Runner:                 runner,
		Outputter:              runner,
		StateDir:               t.TempDir(),
		Now:                    steppingClock(10 * time.Millisecond),
		RolloutPollInterval:    time.Nanosecond,
		RolloutTimeoutOverride: 50 * time.Millisecond,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	d := New(cfg)
	stack := config.Stack{Name: "app", Rollout: &config.Rollout{Services: []string{"web"}}}
	run := newStackRun(stack, baseDir, nil)
	return d, runner, run
}

// steppingClock advances by step on every reading, so a deadline runs out after a known number of polls.
func steppingClock(step time.Duration) func() time.Time {
	var ticks atomic.Int64
	start := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	return func() time.Time { return start.Add(time.Duration(ticks.Add(1)) * step) }
}

// cl builds a running compose ps line with the given id/service/health.
func cl(id, service, health string) containerLine {
	return containerLine{ID: id, Name: id, Service: service, State: "running", Health: health}
}

// psArray renders lines as a `docker compose ps --format json` array.
func psArray(lines ...containerLine) []byte {
	if len(lines) == 0 {
		return []byte("[]")
	}
	b, _ := json.Marshal(lines)
	return b
}

// dockerArgv returns the argv of every `docker …` Run call, in order.
func dockerArgv(calls []runCall) [][]string {
	var out [][]string
	for _, c := range calls {
		if c.name == "docker" {
			out = append(out, c.args)
		}
	}
	return out
}

// dockerArgvContains reports whether any docker call's argv equals want.
func dockerArgvContains(calls []runCall, want ...string) bool {
	for _, argv := range dockerArgv(calls) {
		if slices.Equal(argv, want) {
			return true
		}
	}
	return false
}

// dockerArgvMentions reports whether any docker call's argv contains tok.
func dockerArgvMentions(calls []runCall, tok string) bool {
	for _, argv := range dockerArgv(calls) {
		if slices.Contains(argv, tok) {
			return true
		}
	}
	return false
}

// --- rollService: the per-service cutover -----------------------------------

func TestRollService_StartsCanaryThenDrainsOld(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	// First ps: only the old container. Later ps: old + a healthy canary.
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}

	if err := d.rollService(context.Background(), run, "web", time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Canary started alongside the old container, then the old one drained.
	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--no-deps", "--no-recreate", "--scale", "web=2", "--", "web") {
		t.Errorf("expected scale-up canary command; docker calls=%v", dockerArgv(runner.calls))
	}
	if !dockerArgvContains(runner.calls, "stop", "--", "old1") || !dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("expected old container old1 to be stopped and removed; docker calls=%v", dockerArgv(runner.calls))
	}
	// The new container must survive.
	if dockerArgvContains(runner.calls, "stop", "--", "new1") || dockerArgvContains(runner.calls, "rm", "--", "new1") {
		t.Errorf("canary new1 must not be removed on success; docker calls=%v", dockerArgv(runner.calls))
	}
}

func TestRollService_WaitsDrainDelayThenDrainsOld(t *testing.T) {
	// The drain override stands in for rollout.drain_seconds.
	d, runner, run := rolloutSetup(t, rolloutCompose, func(c *Config) { c.RolloutDrainOverride = 40 * time.Millisecond })
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}

	start := time.Now()
	if err := d.rollService(context.Background(), run, "web", time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The delay only defers the drain, so the proxy can switch over first.
	if !dockerArgvContains(runner.calls, "stop", "--", "old1") || !dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("old container must still be drained after the delay; docker calls=%v", dockerArgv(runner.calls))
	}
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond {
		t.Errorf("expected the drain to wait ~40ms, but rollService returned after %s", elapsed)
	}
}

func TestRollService_FirstDeployPlainUp(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.outputFn = func(int, []string) ([]byte, error) { return psArray(), nil } // nothing running yet

	if err := d.rollService(context.Background(), run, "web", time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--no-deps", "--", "web") {
		t.Errorf("first deploy should be a plain up; docker calls=%v", dockerArgv(runner.calls))
	}
	if dockerArgvMentions(runner.calls, "--scale") {
		t.Errorf("first deploy must not scale (nothing to keep alive); docker calls=%v", dockerArgv(runner.calls))
	}
	if dockerArgvMentions(runner.calls, "stop") || dockerArgvMentions(runner.calls, "rm") {
		t.Errorf("first deploy must not stop/rm anything; docker calls=%v", dockerArgv(runner.calls))
	}
}

func TestRollService_UnhealthyCanaryRemovedOldKept(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	// The canary appears but turns unhealthy.
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "unhealthy")), nil
	}

	err := d.rollService(context.Background(), run, "web", 30*time.Millisecond)
	if err == nil {
		t.Fatal("expected error when the canary turns unhealthy")
	}
	if !errors.Is(err, errCanaryUnhealthy) {
		t.Errorf("error must wrap errCanaryUnhealthy; got %v", err)
	}
	// The canary is cleaned up…
	if !dockerArgvContains(runner.calls, "stop", "--", "new1") || !dockerArgvContains(runner.calls, "rm", "--", "new1") {
		t.Errorf("unhealthy canary new1 must be stopped and removed; docker calls=%v", dockerArgv(runner.calls))
	}
	// …and the old version is never touched — zero downtime even on failure.
	if dockerArgvContains(runner.calls, "stop", "--", "old1") || dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("old container old1 must survive a failed rollout; docker calls=%v", dockerArgv(runner.calls))
	}
}

// --- cleanupCanary: recovery when starting the canary itself failed ----------

// After a failed scale-up the canary's state is unknown, so cleanupCanary re-reads and removes any stray before the git-restore path.
func TestRollService_CanaryStartFailureRemovesStrayCanaryKeepsOld(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.errOnCommand = "--no-recreate" // fail the scale-up up (only it carries this flag)
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		// The cleanup re-read finds a half-started canary despite the up error.
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "starting")), nil
	}

	err := d.rollService(context.Background(), run, "web", time.Second)
	if err == nil {
		t.Fatal("expected the canary start failure to be returned")
	}
	// A start error falls through to the git-restore path, not errCanaryUnhealthy.
	if errors.Is(err, errCanaryUnhealthy) {
		t.Errorf("a canary start error must not classify as errCanaryUnhealthy; got %v", err)
	}
	// The stray canary is cleaned up…
	if !dockerArgvContains(runner.calls, "stop", "--", "new1") || !dockerArgvContains(runner.calls, "rm", "--", "new1") {
		t.Errorf("stray canary new1 must be stopped and removed; docker calls=%v", dockerArgv(runner.calls))
	}
	// …and the old container keeps serving.
	if dockerArgvContains(runner.calls, "stop", "--", "old1") || dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("old container old1 must survive a failed canary start; docker calls=%v", dockerArgv(runner.calls))
	}
}

// cancelAwareRunner fails every command whose context is already cancelled, like os/exec does.
type cancelAwareRunner struct{ *recordingRunner }

func (r cancelAwareRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.recordingRunner.Run(ctx, dir, env, name, args...)
}

// A shutdown during the canary start must still remove the stray canary, on a context that outlives the cancelled run.
func TestRollService_CancelledRunStillRemovesStrayCanary(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	d.runner = cancelAwareRunner{runner}
	ctx, cancel := context.WithCancel(context.Background())
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		cancel() // shutdown lands while the canary is half started
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "starting")), nil
	}
	runner.errOnCommand = "--no-recreate"

	if err := d.rollService(ctx, run, "web", time.Second); err == nil || !strings.Contains(err.Error(), `start canary for "web"`) {
		t.Fatalf("err = %v, want it to contain %q", err, `start canary for "web"`)
	}
	if !dockerArgvContains(runner.calls, "stop", "--", "new1") || !dockerArgvContains(runner.calls, "rm", "--", "new1") {
		t.Errorf("stray canary new1 must be removed despite the cancelled run; docker calls=%v", dockerArgv(runner.calls))
	}
	if dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("old container old1 must survive; docker calls=%v", dockerArgv(runner.calls))
	}
}

// A shutdown while the canary turns unhealthy must still remove it, on a context that outlives the cancelled run.
func TestRollService_CancelledRunStillRemovesUnhealthyCanary(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	d.runner = cancelAwareRunner{runner}
	ctx, cancel := context.WithCancel(context.Background())
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		cancel()
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "unhealthy")), nil
	}

	err := d.rollService(ctx, run, "web", 30*time.Millisecond)
	if !errors.Is(err, errCanaryUnhealthy) {
		t.Fatalf("error must wrap errCanaryUnhealthy; got %v", err)
	}
	if !dockerArgvContains(runner.calls, "stop", "--", "new1") || !dockerArgvContains(runner.calls, "rm", "--", "new1") {
		t.Errorf("unhealthy canary new1 must be removed despite the cancelled run; docker calls=%v", dockerArgv(runner.calls))
	}
	if dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("old container old1 must survive; docker calls=%v", dockerArgv(runner.calls))
	}
}

// If the re-read fails, the start error reaches the caller unchanged and nothing is blindly removed.
func TestRollService_CanaryStartFailureCleanupUnreadableStateStillReturnsStartError(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.errOnCommand = "--no-recreate"
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return nil, errors.New("docker daemon not running")
	}

	err := d.rollService(context.Background(), run, "web", time.Second)
	if err == nil {
		t.Fatal("expected the canary start failure to be returned")
	}
	if !strings.Contains(err.Error(), "start canary") {
		t.Errorf("the original start error must survive a failed cleanup; got %v", err)
	}
	// With the container state unreadable there is nothing safe to remove.
	if dockerArgvMentions(runner.calls, "stop") || dockerArgvMentions(runner.calls, "rm") {
		t.Errorf("no container may be stopped/removed when the state is unreadable; docker calls=%v", dockerArgv(runner.calls))
	}
}

// --- removeContainers: best-effort drain --------------------------------------

func TestRemoveContainers_FailuresAreBestEffort(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "bad") {
			return errors.New("no such container")
		}
		return nil
	}

	d.removeContainers(context.Background(), run, []string{"bad", "", "good"})

	// bad: rm is still attempted even though stop failed.
	if !dockerArgvContains(runner.calls, "stop", "--", "bad") || !dockerArgvContains(runner.calls, "rm", "--", "bad") {
		t.Errorf("both stop and rm must be attempted for bad; docker calls=%v", dockerArgv(runner.calls))
	}
	// good: still processed after bad's failures.
	if !dockerArgvContains(runner.calls, "stop", "--", "good") || !dockerArgvContains(runner.calls, "rm", "--", "good") {
		t.Errorf("later containers must still be removed after a failure; docker calls=%v", dockerArgv(runner.calls))
	}
	// The empty ID never reaches docker.
	if dockerArgvContains(runner.calls, "stop", "--", "") || dockerArgvContains(runner.calls, "rm", "--", "") {
		t.Errorf("empty container IDs must be skipped; docker calls=%v", dockerArgv(runner.calls))
	}
}

// The new version already serves, so a failed drain must not fail the cutover.
func TestRollService_DrainFailureDoesNotFailTheCutover(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}
	runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "stop") && slices.Contains(args, "old1") {
			return errors.New("stop failed")
		}
		return nil
	}

	if err := d.rollService(context.Background(), run, "web", time.Second); err != nil {
		t.Fatalf("a drain failure must not fail the cutover; got %v", err)
	}
	// rm is still attempted after the failed stop.
	if !dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("rm old1 must still be attempted after the failed stop; docker calls=%v", dockerArgv(runner.calls))
	}
}

// --- rolloutTimeout: the canary health-wait deadline ---------------------------

// slowHealthcheckCompose's healthcheck needs 4×60s + 30s = 270s to decide.
const slowHealthcheckCompose = `services:
  web:
    image: nginx:1.25
    healthcheck:
      test: ["CMD", "true"]
      interval: 60s
`

func TestRolloutTimeout_FallbackChain(t *testing.T) {
	tests := []struct {
		name     string
		override time.Duration
		rollout  config.Rollout
		hc       *config.HealthCheck
		compose  string
		want     time.Duration
	}{
		{
			name:    "explicit rollout timeout wins over deploy_health_check",
			rollout: config.Rollout{Services: []string{"web"}, HealthTimeoutSeconds: 25},
			hc:      &config.HealthCheck{TimeoutSeconds: 90},
			want:    25 * time.Second,
		},
		{
			name:    "falls back to the deploy_health_check timeout",
			rollout: config.Rollout{Services: []string{"web"}},
			hc:      &config.HealthCheck{TimeoutSeconds: 90},
			want:    90 * time.Second,
		},
		{
			name:    "without a gate timeout falls back to the healthcheck budget",
			rollout: config.Rollout{Services: []string{"web"}},
			compose: slowHealthcheckCompose,
			want:    270 * time.Second,
		},
		{
			name:    "never below the minimum gate timeout",
			rollout: config.Rollout{Services: []string{"web"}},
			compose: "services:\n  web:\n    image: nginx:1.25\n    healthcheck:\n      interval: 1s\n      timeout: 1s\n",
			want:    config.MinHealthCheckTimeoutSeconds * time.Second,
		},
		{
			name:    "without a compose file falls back to the minimum",
			rollout: config.Rollout{Services: []string{"web"}},
			want:    config.MinHealthCheckTimeoutSeconds * time.Second,
		},
		{
			name:     "test override trumps everything",
			override: 5 * time.Millisecond,
			rollout:  config.Rollout{Services: []string{"web"}, HealthTimeoutSeconds: 25},
			hc:       &config.HealthCheck{TimeoutSeconds: 90},
			want:     5 * time.Millisecond,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var cf *composeFile
			if tc.compose != "" {
				path := filepath.Join(t.TempDir(), "docker-compose.yml")
				writeFile(t, path, tc.compose)
				var err error
				if cf, err = parseComposeFile(path); err != nil {
					t.Fatal(err)
				}
			}
			d := New(Config{Runner: &recordingRunner{}, StateDir: t.TempDir(), RolloutTimeoutOverride: tc.override})
			stack := config.Stack{Name: "app", Rollout: &tc.rollout, DeployHealthCheck: tc.hc}
			if got := d.rolloutTimeout(stack, cf); got != tc.want {
				t.Errorf("rolloutTimeout = %s, want %s", got, tc.want)
			}
		})
	}
}

// startingCanary answers the first ps with old alone, every later one with the canary still starting.
func startingCanary(call int, _ []string) ([]byte, error) {
	if call == 0 {
		return psArray(cl("old1", "web", "healthy")), nil
	}
	return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "starting")), nil
}

func TestRollService_CanaryStillStartingAtTimeoutIsKept(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.outputFn = startingCanary

	err := d.rollService(context.Background(), run, "web", 30*time.Millisecond)

	if !errors.Is(err, errStillStarting) {
		t.Fatalf("a canary still starting at the timeout must wrap errStillStarting; got %v", err)
	}
	if errors.Is(err, errCanaryUnhealthy) {
		t.Errorf("a starting canary is undecided, not unhealthy; got %v", err)
	}
	if !strings.Contains(err.Error(), "container new1 is starting") {
		t.Errorf("error should name the starting canary; got %v", err)
	}
	if dockerArgvMentions(runner.calls, "new1") || dockerArgvMentions(runner.calls, "old1") {
		t.Errorf("neither the starting canary nor the old container may be stopped; docker calls=%v", dockerArgv(runner.calls))
	}
	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--no-deps", "--no-recreate", "--scale", "web=2", "--", "web") {
		t.Errorf("expected the canary scale-up; docker calls=%v", dockerArgv(runner.calls))
	}
}

func TestWaitCanaryHealthy_UnhealthyCanaryFailsWithoutWaitingOut(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.outputFn = func(int, []string) ([]byte, error) {
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "unhealthy")), nil
	}

	_, err := d.waitCanaryHealthy(context.Background(), run, "web", map[string]bool{"old1": true}, time.Hour)

	if err == nil || errors.Is(err, errStillStarting) {
		t.Fatalf("an unhealthy canary is a decided failure; got %v", err)
	}
	if got := len(runner.outputCalls); got != 1 {
		t.Errorf("expected the wait to stop at the first unhealthy read, got %d reads", got)
	}
}

func TestRollout_CanaryStillStartingHoldsWithoutRollback(t *testing.T) {
	d, runner, run := rolloutSetup(t, slowHealthcheckCompose, func(c *Config) {
		c.RolloutTimeoutOverride = 0
		c.Now = steppingClock(10 * time.Second)
	})
	run.stack.Rollout.HealthTimeoutSeconds = 30
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	runner.outputFn = startingCanary

	err = d.rollout(context.Background(), run, compose, newEmptyState())

	if !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("a still-starting canary must hold the change (ErrNewVersionFailed); got %v", err)
	}
	if errors.Is(err, ErrRolledBack) || errors.Is(err, ErrRollbackUnhealthy) {
		t.Errorf("an undecided canary must not report a rollback; got %v", err)
	}
	for _, want := range []string{
		`canary for "web" still starting after 30s`,
		"the canary keeps running beside the old version",
		"not rolled back",
		"POST /api/stacks/app/retry",
		"rollout.health_timeout_seconds: 30 is below the compose healthcheck budget of 270s",
		"set it to at least 270",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected %q in the error; got %v", want, err)
		}
	}
	if dockerArgvMentions(runner.calls, "new1") || dockerArgvMentions(runner.calls, "old1") {
		t.Errorf("no container may be stopped on an undecided canary; docker calls=%v", dockerArgv(runner.calls))
	}
}

// --- rollout: orchestration --------------------------------------------------

func TestRollout_UpsNonRolledBeforeCuttingOverRolled(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}

	if err := d.rollout(context.Background(), run, compose, newEmptyState()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	argv := dockerArgv(runner.calls)
	// The non-rolled db comes up in place first…
	if len(argv) == 0 || !slices.Equal(argv[0], []string{"compose", "up", "-d", "--remove-orphans", "--", "db"}) {
		t.Fatalf("first command should be an in-place up of the non-rolled db; got %v", argv)
	}
	// …then the rolled web cuts over.
	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--no-deps", "--no-recreate", "--scale", "web=2", "--", "web") {
		t.Errorf("expected web to cut over after db; docker calls=%v", argv)
	}
	// The rolled service is never brought up in place.
	if dockerArgvContains(runner.calls, "compose", "up", "-d", "--remove-orphans", "web") {
		t.Errorf("rolled service web must not be recreated in place; docker calls=%v", argv)
	}
}

func TestRollout_CanaryFailureWrapsErrRolledBack(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "unhealthy")), nil
	}

	err = d.rollout(context.Background(), run, compose, newEmptyState())
	if err == nil {
		t.Fatal("expected error when the canary turns unhealthy")
	}
	// The old container never left: rolled_back with no git-restore leg.
	if !errors.Is(err, ErrRolledBack) {
		t.Errorf("canary failure must map to ErrRolledBack; got %v", err)
	}
	if dockerArgvMentions(runner.calls, "old1") {
		t.Errorf("old1 must never be stopped/removed on a canary failure; docker calls=%v", dockerArgv(runner.calls))
	}
}

func TestRollout_NilComposeFails(t *testing.T) {
	d, _, run := rolloutSetup(t, rolloutCompose)
	if err := d.rollout(context.Background(), run, nil, newEmptyState()); err == nil || !strings.Contains(err.Error(), "compose file could not be parsed") {
		t.Fatalf("err = %v, want it to contain %q", err, "compose file could not be parsed")
	}
}

// --- deployStackIfChanged integration ---------------------------------------

func TestDeployStack_RolloutTakesCutoverPathAndSucceeds(t *testing.T) {
	baseDir := t.TempDir()
	stackDir := filepath.Join(baseDir, "app")
	if err := os.MkdirAll(stackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stackDir, "docker-compose.yml"), rolloutCompose)

	runner := &recordingRunner{}
	canaryReads := 0
	runner.outputFn = func(_ int, args []string) ([]byte, error) {
		if isHealthcheckInspect(args) {
			return []byte("null\n"), nil // db has no healthcheck
		}
		if isReadinessRead(args) {
			return psArray(cl("db1", "db", ""), cl("new1", "web", "healthy")), nil
		}
		canaryReads++
		if canaryReads == 1 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}
	var got events.DeployEvent
	d := New(Config{
		Runner:                 runner,
		Outputter:              runner,
		RepoDir:                baseDir,
		StateDir:               t.TempDir(),
		RolloutPollInterval:    time.Millisecond,
		RolloutTimeoutOverride: time.Second,
		EventSink:              func(e events.DeployEvent) { got = e },
	})

	stack := config.Stack{Name: "app", Rollout: &config.Rollout{Services: []string{"web"}}}
	state := newEmptyState()
	if err := d.deployStackIfChanged(context.Background(), stack, baseDir, "", nil, state); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got.Status != events.StatusSuccess {
		t.Errorf("event status = %q, want success", got.Status)
	}
	// The rollout path ran — a scale-up canary, not a whole-stack in-place up.
	if !dockerArgvMentions(runner.calls, "--scale") {
		t.Errorf("expected the rollout cutover (scale-up); docker calls=%v", dockerArgv(runner.calls))
	}
	if state.Stacks["app"] == nil {
		t.Error("a successful rollout must record stack state")
	}
}

// --- validation --------------------------------------------------------------

// --- ps parsing --------------------------------------------------------------

func TestParseComposeJSON_ContainerLines(t *testing.T) {
	arr := `[{"ID":"a","Service":"web","Health":"healthy"},{"ID":"b","Service":"web","Health":"starting"}]`
	nd := `{"ID":"a","Service":"web","Health":"healthy"}
{"ID":"b","Service":"web","Health":"starting"}`

	for _, form := range []struct {
		name string
		in   string
	}{{"array", arr}, {"ndjson", nd}} {
		t.Run(form.name, func(t *testing.T) {
			lines, err := parseComposeJSON[containerLine]([]byte(form.in))
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != 2 || lines[0].ID != "a" || lines[1].Health != "starting" {
				t.Errorf("parsed %+v, want two lines a/healthy, b/starting", lines)
			}
		})
	}

	t.Run("empty", func(t *testing.T) {
		lines, err := parseComposeJSON[containerLine]([]byte("  \n"))
		if err != nil || lines != nil {
			t.Errorf("empty output should parse to nil,nil; got %v,%v", lines, err)
		}
	})
}

// The caller picks recovery by errCanaryUnhealthy, so every cause must carry it; the diagnosis rides along via %w.
func TestWaitCanaryHealthy_EveryFailureCauseStillClassifiesAsUnhealthy(t *testing.T) {
	tests := []struct {
		name    string
		outputs func(call int, argv []string) ([]byte, error)
		wantMsg string
	}{
		{
			name: "no canary container ever appears",
			outputs: func(int, []string) ([]byte, error) {
				return psArray(cl("old1", "web", "healthy")), nil
			},
			wantMsg: "no canary container appeared",
		},
		{
			name: "docker cannot be reached while polling",
			outputs: func(call int, _ []string) ([]byte, error) {
				if call == 0 {
					return psArray(cl("old1", "web", "healthy")), nil
				}
				return nil, errors.New("docker daemon not running")
			},
			wantMsg: "docker daemon not running",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, runner, run := rolloutSetup(t, rolloutCompose)
			runner.outputFn = tc.outputs

			err := d.rollService(context.Background(), run, "web", 30*time.Millisecond)
			if err == nil {
				t.Fatal("expected an error when the canary never becomes healthy")
			}
			if !errors.Is(err, errCanaryUnhealthy) {
				t.Errorf("error must wrap errCanaryUnhealthy so the caller keeps the old container; got %v", err)
			}
			// The cause must reach the message, or a broken canary looks like a broken docker.
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("error should name the cause %q; got %v", tc.wantMsg, err)
			}
		})
	}
}

const rolloutTwoServicesCompose = `services:
  web:
    image: nginx:1.25
    healthcheck:
      test: ["CMD", "true"]
  api:
    image: api:2
    healthcheck:
      test: ["CMD", "true"]
`

// A later canary failure leaves earlier services already switched, so it must restore the base version instead of claiming a clean rolled_back.
func TestRollout_SecondCanaryFailureRestoresAlreadySwitchedServices(t *testing.T) {
	cr := &fakeCommitReader{files: map[string][]byte{}}
	d, runner, run := rolloutSetup(t, rolloutTwoServicesCompose, func(c *Config) { c.CommitReader = cr })
	run.stack.Rollout = &config.Rollout{Services: []string{"web", "api"}}
	cr.files["base-sha:"+run.composePath] = []byte(rolloutTwoServicesCompose)
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	polls := map[string]int{}
	runner.outputFn = func(_ int, args []string) ([]byte, error) {
		service := args[len(args)-1]
		polls[service]++
		old := cl("old-"+service, service, "healthy")
		if polls[service] == 1 {
			return psArray(old), nil
		}
		health := "healthy"
		if service == "api" {
			health = "unhealthy"
		}
		return psArray(old, cl("new-"+service, service, health)), nil
	}
	state := newEmptyState()
	state.LastDeployedCommit = "base-sha"

	err = d.rollout(context.Background(), run, compose, state)
	if err == nil {
		t.Fatal("expected an error when the second canary turns unhealthy")
	}
	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the base version is restored, expected ErrRolledBack; got %v", err)
	}
	if !dockerArgvMentions(runner.calls, "old-web") {
		t.Fatalf("web was already switched; docker calls=%v", dockerArgv(runner.calls))
	}
	// The restore is a compose up of the base file, the proof the rollback leg ran.
	var restoreUps int
	for _, c := range runner.calls {
		if slices.Contains(c.args, "up") && !slices.Contains(c.args, "--no-deps") {
			restoreUps++
		}
	}
	if restoreUps != 1 {
		t.Errorf("expected exactly one restoring up, got %d: %v", restoreUps, dockerArgv(runner.calls))
	}
}

// Without a base to restore, the failure must say which services were already switched and must not read as a clean rollback.
func TestRollout_SecondCanaryFailureWithoutBaseNamesSwitchedServices(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutTwoServicesCompose)
	run.stack.Rollout = &config.Rollout{Services: []string{"web", "api"}}
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	polls := map[string]int{}
	runner.outputFn = func(_ int, args []string) ([]byte, error) {
		service := args[len(args)-1]
		polls[service]++
		old := cl("old-"+service, service, "healthy")
		if polls[service] == 1 {
			return psArray(old), nil
		}
		health := "healthy"
		if service == "api" {
			health = "unhealthy"
		}
		return psArray(old, cl("new-"+service, service, health)), nil
	}

	err = d.rollout(context.Background(), run, compose, newEmptyState())
	if err == nil || errors.Is(err, ErrRolledBack) {
		t.Fatalf("expected a non-rolled-back failure; got %v", err)
	}
	if !errors.Is(err, ErrNewVersionFailed) {
		t.Errorf("the failure must hold the change: %v", err)
	}
	if !strings.Contains(err.Error(), "already switched to the new version") || !strings.Contains(err.Error(), "web") {
		t.Errorf("error must name the switched services; got %v", err)
	}
}

func TestRollout_ReadsWithTheStackEnvFiles(t *testing.T) {
	d, runner, run := rolloutSetup(t, composeWithHealthcheck("nginx:1.26"))
	runner.outputFn = requireComposeVar(runner, "VAR", nil)
	run.stack.Name = "app"
	run.stack.Rollout.Services = []string{"app"}
	run.stack.EnvFiles = []string{writeEnvFile(t, "VAR=from-env-file\n")}
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}

	if err := d.rollout(context.Background(), run, compose, newEmptyState()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(runner.outputCalls) == 0 {
		t.Fatal("expected the rollout to read container state")
	}
}
