package deploy

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/command"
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
	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--remove-orphans", "--no-deps", "--no-recreate", "--scale", "web=2", "--", "web") {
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

	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--remove-orphans", "--no-deps", "--", "web") {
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
	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--remove-orphans", "--no-deps", "--no-recreate", "--scale", "web=2", "--", "web") {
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
	runner.outputFn = withStackListing(startingCanary, cl("old1", "web", "healthy"))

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
	runner.outputFn = withStackListing(func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}, cl("old1", "web", "healthy"))

	if err := d.rollout(context.Background(), run, compose, newEmptyState()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	argv := dockerArgv(runner.calls)
	// The non-rolled db comes up in place first…
	if len(argv) == 0 || !slices.Equal(argv[0], []string{"compose", "up", "-d", "--remove-orphans", "--", "db"}) {
		t.Fatalf("first command should be an in-place up of the non-rolled db; got %v", argv)
	}
	// …then the rolled web cuts over.
	if !dockerArgvContains(runner.calls, "compose", "up", "-d", "--remove-orphans", "--no-deps", "--no-recreate", "--scale", "web=2", "--", "web") {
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
	runner.outputFn = withStackListing(func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "unhealthy")), nil
	}, cl("old1", "web", "healthy"))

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
	runner.outputFn = withStackListing(func(_ int, args []string) ([]byte, error) {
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
	}, cl("old1", "web", "healthy"))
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
			wantMsg: "no canary appeared",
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

// secondCanaryFails switches web and fails the canary of api.
func secondCanaryFails(t *testing.T) *failedRolloutEnv {
	t.Helper()
	env := newFailedRolloutEnv(t, rolloutTwoServicesCompose, rolloutTwoServicesCompose, map[string]string{"web": "old-web", "api": "old-api"})
	env.run.stack.Rollout = &config.Rollout{Services: []string{"web", "api"}}
	env.docker.unhealthy = map[string]bool{"api": true}
	env.docker.recreates = map[string]bool{"web": true, "api": true}
	return env
}

// A later canary failure leaves earlier services already switched, so it must restore the base version instead of claiming a clean rolled_back.
func TestRollout_SecondCanaryFailureRestoresAlreadySwitchedServices(t *testing.T) {
	env := secondCanaryFails(t)

	if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the base version is restored, expected ErrRolledBack; got %v", err)
	}
	// api never left the old version, so only web is restored.
	assertRestoreUps(t, env.docker.restoreUps(), "up -d --remove-orphans --no-deps -- web")
	assertIDs(t, env.docker.ids(), map[string]string{"web": "restored-web", "api": "old-api"})
}

// Without a base to restore, the failure must say which services were already switched and must not read as a clean rollback.
func TestRollout_SecondCanaryFailureWithoutBaseNamesSwitchedServices(t *testing.T) {
	env := secondCanaryFails(t)
	env.state.LastDeployedCommit = ""

	err := env.rollout(t)
	if err == nil || errors.Is(err, ErrRolledBack) {
		t.Fatalf("expected a non-rolled-back failure; got %v", err)
	}
	if !errors.Is(err, ErrNewVersionFailed) {
		t.Errorf("the failure must hold the change: %v", err)
	}
	if !strings.HasSuffix(err.Error(), "services left on the new version: web") {
		t.Errorf("error must name the switched service and only it; got %v", err)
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

const (
	wholeStackUp = "compose up -d --remove-orphans"
	namedWebUp   = "compose up -d --no-deps -- web"
)

// upLines returns the argv of every `up`, joined.
func upLines(calls []runCall) []string {
	var out []string
	for _, argv := range dockerArgv(calls) {
		if slices.Contains(argv, "up") {
			out = append(out, strings.Join(argv, " "))
		}
	}
	return out
}

func stopped(id, service, state string) containerLine {
	return containerLine{ID: id, Name: id, Service: service, State: state}
}

// --- services skipper cannot name ---------------------------------------------

func TestDeployStack_RolloutAppliesAChangeOfAnIncludedFile(t *testing.T) {
	d, runner, run := rolloutSetup(t, "include:\n  - db.yml\n"+composeWithWeb())
	included := filepath.Join(filepath.Dir(run.composePath), "db.yml")
	writeFile(t, included, "services:\n  db:\n    image: postgres:16\n")
	runner.outputFn = func(_ int, args []string) ([]byte, error) {
		if !slices.Contains(args, "ps") {
			return nil, nil
		}
		return psArray(cl("web1", "web", "healthy")), nil
	}
	baseDir := filepath.Dir(filepath.Dir(run.composePath))
	state := newEmptyState()
	deploy := func() error {
		return d.deployStackIfChanged(context.Background(), run.stack, baseDir, "", nil, state)
	}
	if err := deploy(); err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	recorded := state.Stacks["app"][included]

	writeFile(t, included, "services:\n  db:\n    image: postgres:17\n")
	runner.calls = nil
	runner.errOnCommand = "up"
	if err := deploy(); !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("err = %v, want the failed up to hold the change", err)
	}
	if got := state.Stacks["app"][included]; recorded == "" || got != recorded {
		t.Errorf("recorded hash = %q, want %q kept after the failed up", got, recorded)
	}

	delete(state.Held, "app")
	runner.calls = nil
	runner.errOnCommand = ""
	if err := deploy(); err != nil {
		t.Fatalf("second deploy: %v", err)
	}
	if got, want := upLines(runner.calls), []string{wholeStackUp, namedWebUp}; !slices.Equal(got, want) {
		t.Errorf("ups = %q, want %q", got, want)
	}
	if got := state.Stacks["app"][included]; got == recorded {
		t.Error("the applied change must be recorded")
	}
}

func composeWithWeb() string {
	return strings.Replace(composeWithHealthcheck("nginx:1.25"), "app:", "web:", 1)
}

func TestRollout_RollsOnlyWhenEveryServiceIsKnown(t *testing.T) {
	canaryUp := []string{"compose up -d --remove-orphans --no-deps --no-recreate --scale web=2 -- web"}
	inPlace := []string{wholeStackUp, namedWebUp}
	const addsWorker = "services:\n  worker:\n    image: worker:1\n"
	const changesWeb = "services:\n  web:\n    image: nginx:1.26\n"
	for _, tc := range []struct {
		name       string
		include    bool
		overrides  map[string]string
		projectDir bool
		want       []string
	}{
		{name: "main file alone", want: canaryUp},
		{name: "include", include: true, want: inPlace},
		{name: "override adds a service", overrides: map[string]string{"docker-compose.override.yml": addsWorker}, want: inPlace},
		{name: "override includes a file", overrides: map[string]string{"compose.override.yaml": "include:\n  - db.yml\n"}, want: inPlace},
		{name: "unparseable override", overrides: map[string]string{"compose.override.yml": "services: ["}, want: inPlace},
		{name: "override changes a known service", overrides: map[string]string{"compose.override.yml": changesWeb}, want: canaryUp},
		{name: "empty override", overrides: map[string]string{"compose.override.yml": ""}, want: canaryUp},
		{name: "compose loads only the first override", overrides: map[string]string{"compose.override.yml": changesWeb, "docker-compose.override.yml": addsWorker}, want: canaryUp},
		{name: "a project directory loads no override", overrides: map[string]string{"compose.override.yml": addsWorker}, projectDir: true, want: canaryUp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := composeWithWeb()
			if tc.include {
				content = "include:\n  - db.yml\n" + content
			}
			d, runner, run := rolloutSetup(t, content)
			newRolloutDocker(runner, map[string]string{"web": "old-web"})
			for name, override := range tc.overrides {
				writeFile(t, filepath.Join(filepath.Dir(run.composePath), name), override)
			}
			if tc.projectDir {
				run.projectDir = t.TempDir()
				tc.want = []string{strings.Replace(tc.want[0], "compose", "compose -f "+run.composePath+" --project-directory "+run.projectDir, 1)}
			}
			cf, err := parseComposeFile(run.composePath)
			if err != nil {
				t.Fatal(err)
			}

			if err := d.rollout(context.Background(), run, cf, newEmptyState()); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got := upLines(runner.calls); !slices.Equal(got, tc.want) {
				t.Errorf("ups = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRollout_AnIneligibleServiceFailsAlsoWithAnInclude(t *testing.T) {
	d, runner, run := rolloutSetup(t, "include:\n  - db.yml\n"+composeWithWeb())
	run.stack.Rollout.Services = []string{"typo"}
	cf, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}

	err = d.rollout(context.Background(), run, cf, newEmptyState())

	if err == nil || !strings.Contains(err.Error(), `service "typo" is not defined`) {
		t.Fatalf("err = %v, want the unknown service refused", err)
	}
	if got := dockerArgv(runner.calls); len(got) != 0 {
		t.Errorf("docker calls = %v, want none", got)
	}
}

// --- services deleted from Git ------------------------------------------------

func TestRollout_RemovesADeletedServiceWhenAllOthersAreRolled(t *testing.T) {
	for name, ids := range map[string]map[string]string{
		"cutover":           {"web": "old-web", "worker": "old-worker"},
		"web never started": {"worker": "old-worker"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), ids)
			env.docker.unhealthy = nil
			env.docker.failUp = env.docker.removeOrphan("worker")

			if err := env.rollout(t); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got, ok := env.docker.ids()["worker"]; ok {
				t.Errorf("the deleted worker still runs as %q; ups = %q", got, upLines(env.docker.runner.calls))
			}
		})
	}
}

// removeOrphan drops the service on the first deploy `up` that removes orphans.
func (f *rolloutDocker) removeOrphan(service string) func(args []string) error {
	return func(args []string) error {
		if isDeployUp(args) && slices.Contains(args, "--remove-orphans") {
			delete(f.containers, service)
		}
		return nil
	}
}

func TestRollout_CanaryFailureBringsBackTheDeletedService(t *testing.T) {
	base := composeWithWeb() + "  worker:\n    image: worker:1\n"
	for _, tc := range []struct {
		name      string
		failReads bool
		restoreUp []string
	}{
		{name: "known containers", restoreUp: []string{"up -d --remove-orphans --no-deps -- worker"}},
		{name: "unreadable containers", failReads: true, restoreUp: []string{"up -d --remove-orphans -- web worker"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFailedRolloutEnv(t, base, composeWithWeb(), map[string]string{"web": "old-web", "worker": "old-worker"})
			env.docker.failUp = env.docker.removeOrphan("worker")
			env.docker.recreates = map[string]bool{"worker": true}
			env.docker.failReads = tc.failReads

			if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
				t.Fatalf("err = %v, want ErrRolledBack", err)
			}
			assertRestoreUps(t, env.docker.restoreUps(), tc.restoreUp...)
			assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "worker": "restored-worker"})
		})
	}
}

// --- a rollout cut off while draining -----------------------------------------

func TestRollService_CancelledDrainStillRemovesTheOldContainer(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose, func(c *Config) { c.RolloutDrainOverride = time.Hour })
	d.runner = cancelAwareRunner{runner}
	ctx, cancel := context.WithCancel(context.Background())
	runner.outputFn = func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		cancel() // shutdown lands once the canary is healthy
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
	}

	if err := d.rollService(ctx, run, "web", time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !dockerArgvContains(runner.calls, "stop", "--", "old1") || !dockerArgvContains(runner.calls, "rm", "--", "old1") {
		t.Errorf("old1 must be removed despite the cancelled run; docker calls=%v", dockerArgv(runner.calls))
	}
	if dockerArgvMentions(runner.calls, "new1") {
		t.Errorf("the healthy canary must survive; docker calls=%v", dockerArgv(runner.calls))
	}
}

// slowStopRunner is a docker whose `stop` takes a fixed time unless its context ends first.
type slowStopRunner struct {
	*recordingRunner
	takes   time.Duration
	stopErr error
}

func (r *slowStopRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if args[0] == "stop" {
		select {
		case <-ctx.Done():
			r.stopErr = ctx.Err()
		case <-time.After(r.takes):
		}
	}
	return r.recordingRunner.Run(ctx, dir, env, name, args...)
}

func TestRollService_DrainIsLimitedOnlyAfterTheRunIsCancelled(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cancelled bool
		takes     time.Duration
		wantErr   error
		wantTook  time.Duration
	}{
		{name: "a long stop of a live run", takes: time.Hour, wantTook: time.Hour},
		{name: "a short stop of a cancelled run", cancelled: true, takes: time.Minute, wantTook: time.Minute},
		{name: "a hanging stop of a cancelled run", cancelled: true, takes: time.Hour, wantErr: context.Canceled, wantTook: 2 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, runner, run := rolloutSetup(t, rolloutCompose)
				slow := &slowStopRunner{recordingRunner: runner, takes: tc.takes}
				d.runner = slow
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				runner.outputFn = func(call int, _ []string) ([]byte, error) {
					if call == 0 {
						return psArray(cl("old1", "web", "healthy")), nil
					}
					if tc.cancelled {
						cancel()
					}
					return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "healthy")), nil
				}

				start := time.Now()
				if err := d.rollService(ctx, run, "web", time.Second); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !errors.Is(slow.stopErr, tc.wantErr) {
					t.Errorf("stop ended with %v, want %v", slow.stopErr, tc.wantErr)
				}
				if took := time.Since(start); took != tc.wantTook {
					t.Errorf("the drain took %s, want %s", took, tc.wantTook)
				}
			})
		})
	}
}

// Compose would start the stopped old container as the canary, and the running new version would be drained.
func TestRollout_RemovesAStoppedContainerBeforeTheCanary(t *testing.T) {
	for _, state := range []string{"exited", "created", "dead"} {
		t.Run(state, func(t *testing.T) {
			env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), map[string]string{"web": "new-web"})
			env.docker.unhealthy = nil
			env.docker.containers["web"] = append(env.docker.containers["web"], stopped("old-web", "web", state))

			if err := env.rollout(t); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			assertIDs(t, env.docker.ids(), map[string]string{"web": "canary-web"})
			calls := dockerArgv(env.docker.runner.calls)
			if len(calls) == 0 || !slices.Equal(calls[0], []string{"rm", "--", "old-web"}) {
				t.Errorf("docker calls = %v, want the stopped container removed first", calls)
			}
			if !dockerArgvMentions(env.docker.runner.calls, "web=2") {
				t.Errorf("docker calls = %v, want the stopped container left out of the scale", calls)
			}
		})
	}
}

func TestRollService_AStoppedContainerThatCannotBeRemovedStopsTheRollout(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.errOnCommand = "rm"
	runner.outputFn = func(int, []string) ([]byte, error) {
		return psArray(cl("new1", "web", "healthy"), stopped("old1", "web", "exited")), nil
	}

	err := d.rollService(context.Background(), run, "web", time.Second)

	if err == nil || !strings.Contains(err.Error(), `remove stopped container old1 of "web"`) {
		t.Fatalf("err = %v, want it to name the stopped container", err)
	}
	if got := upLines(runner.calls); len(got) != 0 {
		t.Errorf("ups = %q, want none", got)
	}
}

func TestRollService_OnlyStoppedContainersMeansPlainUp(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	runner.outputFn = func(int, []string) ([]byte, error) {
		return psArray(stopped("old1", "web", "exited")), nil
	}

	if err := d.rollService(context.Background(), run, "web", time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := [][]string{{"compose", "up", "-d", "--remove-orphans", "--no-deps", "--", "web"}}
	if got := dockerArgv(runner.calls); len(got) != 1 || !slices.Equal(got[0], want[0]) {
		t.Errorf("docker calls = %v, want %v", got, want)
	}
}

// Clearing a stopped leftover changes nothing that ran, so it must not turn a clean canary removal into a restore.
func TestRollout_CanaryFailureAfterClearingAStoppedContainerRestoresNothing(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreBaseCompose, map[string]string{"web": "new-web", "db": "old-db"})
	env.docker.containers["web"] = append(env.docker.containers["web"], stopped("old-web", "web", "exited"))
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)

	err := env.rollout(t)

	if got := failureStatus(err); got != events.StatusRolledBack {
		t.Fatalf("status = %q, err = %v, want rolled_back", got, err)
	}
	assertRestoreUps(t, env.docker.restoreUps())
	assertIDs(t, env.docker.ids(), map[string]string{"web": "new-web", "db": "old-db"})
}

func TestRollService_CrashedCanaryIsRemovedAtOnce(t *testing.T) {
	env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), map[string]string{"web": "old-web"})
	list := env.docker.runner.outputFn
	env.docker.runner.outputFn = func(call int, args []string) ([]byte, error) {
		if canary := env.docker.containers["web"]; len(canary) == 2 {
			canary[1].State, canary[1].Health, canary[1].ExitCode = "exited", "", 1
		}
		return list(call, args)
	}

	err := env.d.rollService(context.Background(), env.run, "web", time.Hour)

	if !errors.Is(err, errCanaryUnhealthy) || !strings.Contains(err.Error(), "container canary-web exited with code 1") {
		t.Fatalf("err = %v, want the crashed canary named", err)
	}
	assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web"})
}

// --- one-off containers ------------------------------------------------------

// oneOff renders the ps line of a `docker compose run web` container with the ID job.
func oneOff(state string, exitCode int) string {
	return fmt.Sprintf(`{"ID":"job","Name":"app-web-run-1","Service":"web","State":%q,"ExitCode":%d,"Labels":"com.docker.compose.project=app,com.docker.compose.oneoff=True,com.docker.compose.service=web"}`, state, exitCode)
}

// assertOneOffUntouched fails when a docker call names the one-off container.
func assertOneOffUntouched(t *testing.T, env *failedRolloutEnv) {
	t.Helper()
	if dockerArgvMentions(env.docker.runner.calls, "job") {
		t.Errorf("docker calls = %v, want the one-off container left alone", dockerArgv(env.docker.runner.calls))
	}
}

func TestRollout_AOneOffContainerIsNoReplica(t *testing.T) {
	for name, line := range map[string]string{
		"running":              oneOff("running", 0),
		"exited":               oneOff("exited", 0),
		"labels as an object":  `{"ID":"job","Service":"web","State":"running","Labels":{"com.docker.compose.oneoff":"True"}}`,
		"running and starting": `{"ID":"job","Service":"web","State":"running","Health":"starting","Labels":"com.docker.compose.oneoff=True"}`,
	} {
		t.Run(name, func(t *testing.T) {
			env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), map[string]string{"web": "old-web"})
			env.docker.unhealthy = nil
			env.docker.oneOffs = []string{line}

			if err := env.rollout(t); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			assertIDs(t, env.docker.ids(), map[string]string{"web": "canary-web"})
			if !dockerArgvMentions(env.docker.runner.calls, "web=2") {
				t.Errorf("docker calls = %v, want the one-off container left out of the scale", dockerArgv(env.docker.runner.calls))
			}
			assertOneOffUntouched(t, env)
		})
	}
}

func TestRollService_OnlyAOneOffContainerMeansPlainUp(t *testing.T) {
	env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), nil)
	env.docker.unhealthy = nil
	env.docker.oneOffs = []string{oneOff("running", 0)}

	if err := env.d.rollService(context.Background(), env.run, "web", time.Hour); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := [][]string{{"compose", "up", "-d", "--remove-orphans", "--no-deps", "--", "web"}}
	if got := dockerArgv(env.docker.runner.calls); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("docker calls = %v, want %v", got, want)
	}
}

// startOneOffWithCanary lists the one-off container from the canary's start on.
func startOneOffWithCanary(env *failedRolloutEnv, line string) {
	apply := env.docker.runner.failFn
	env.docker.runner.failFn = func(name string, args []string) error {
		if slices.Contains(args, "--scale") {
			env.docker.oneOffs = []string{line}
		}
		return apply(name, args)
	}
}

func TestRollService_AOneOffThatFailsBesideTheCanaryDoesNotFailIt(t *testing.T) {
	env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), map[string]string{"web": "old-web"})
	env.docker.unhealthy = nil
	startOneOffWithCanary(env, oneOff("exited", 1))
	polls := 0
	list := env.docker.runner.outputFn
	env.docker.runner.outputFn = func(call int, args []string) ([]byte, error) {
		if web := env.docker.containers["web"]; len(web) == 2 {
			polls++
			web[1].Health = "starting"
			if polls > 1 {
				web[1].Health = "healthy"
			}
		}
		return list(call, args)
	}

	if err := env.d.rollService(context.Background(), env.run, "web", time.Hour); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertIDs(t, env.docker.ids(), map[string]string{"web": "canary-web"})
	assertOneOffUntouched(t, env)
}

func TestRollout_AOneOffContainerDoesNotCountAsAChange(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreBaseCompose, map[string]string{"web": "old-web", "db": "old-db"})
	startOneOffWithCanary(env, oneOff("running", 0))

	err := env.rollout(t)

	if got := failureStatus(err); got != events.StatusRolledBack {
		t.Fatalf("status = %q, err = %v, want rolled_back", got, err)
	}
	assertRestoreUps(t, env.docker.restoreUps())
	assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": "old-db"})
	assertOneOffUntouched(t, env)
}

func TestRollout_ALabelValueCannotMakeAReplicaAOneOff(t *testing.T) {
	env := newFailedRolloutEnv(t, composeWithWeb(), composeWithWeb(), nil)
	env.docker.unhealthy = nil
	env.docker.oneOffs = []string{`{"ID":"job","Service":"web","State":"running","Health":"healthy","Labels":"note=a,com.docker.compose.oneoff=True,com.docker.compose.oneoff=False"}`}

	if err := env.rollout(t); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !dockerArgvMentions(env.docker.runner.calls, "web=2") || !dockerArgvContains(env.docker.runner.calls, "rm", "--", "job") {
		t.Errorf("docker calls = %v, want the replica cut over", dockerArgv(env.docker.runner.calls))
	}
}

// --- the rolled services of a stack deployed in place -------------------------

// inPlaceCase is a change that makes the stack deploy in place, in a stack without a gate.
type inPlaceCase struct {
	name     string
	override bool // an override adds a service, else the compose file gets an include:
	gateOff  func(*config.Stack)
}

func inPlaceCases() []inPlaceCase {
	disabled := false
	off := func(s *config.Stack) { s.DeployHealthCheck = &config.HealthCheck{Enabled: &disabled} }
	onDemand := func(s *config.Stack) { s.OnDemandContainers = []string{"job"} }
	return []inPlaceCase{
		{name: "include, gate off", gateOff: off},
		{name: "include, on-demand", gateOff: onDemand},
		{name: "override, gate off", override: true, gateOff: off},
		{name: "override, on-demand", override: true, gateOff: onDemand},
	}
}

// newInPlaceEnv is a stack whose whole-stack up replaces old-web by the given container.
func newInPlaceEnv(t *testing.T, tc inPlaceCase, web ...containerLine) *failedRolloutEnv {
	t.Helper()
	next := composeWithWeb()
	if !tc.override {
		next = "include:\n  - db.yml\n" + next
	}
	env := newFailedRolloutEnv(t, composeWithWeb(), next, map[string]string{"web": "old-web"})
	dir := filepath.Dir(env.run.composePath)
	if tc.override {
		writeFile(t, filepath.Join(dir, "compose.override.yml"), "services:\n  db:\n    image: postgres:16\n")
	} else {
		writeFile(t, filepath.Join(dir, "db.yml"), "services:\n  db:\n    image: postgres:16\n")
	}
	tc.gateOff(&env.run.stack)
	env.docker.recreates = map[string]bool{"web": true}
	env.docker.failUp = func(args []string) error {
		if isDeployUp(args) {
			env.docker.containers["web"] = web
		}
		return nil
	}
	return env
}

func (env *failedRolloutEnv) deploy() error {
	baseDir := filepath.Dir(filepath.Dir(env.run.composePath))
	return env.d.deployStackIfChanged(context.Background(), env.run.stack, baseDir, "", nil, env.state)
}

func TestDeployStack_InPlaceRolloutRollsBackAnUnhealthyServiceWithoutAGate(t *testing.T) {
	for _, tc := range inPlaceCases() {
		t.Run(tc.name, func(t *testing.T) {
			env := newInPlaceEnv(t, tc, cl("new-web", "web", "unhealthy"))

			err := env.deploy()

			if got := failureStatus(err); err == nil || got != events.StatusRolledBack {
				t.Fatalf("status = %q, err = %v, want rolled_back", got, err)
			}
			if !strings.Contains(err.Error(), "container new-web is unhealthy") {
				t.Errorf("err = %v, want it to name the unhealthy container", err)
			}
			if _, held := env.state.heldFor("app"); !held {
				t.Error("the failed change must be held")
			}
			if got := env.state.hashesFor("app"); len(got) != 0 {
				t.Errorf("recorded hashes = %v, want none", got)
			}
			assertIDs(t, env.docker.ids(), map[string]string{"web": "restored-web"})
		})
	}
}

func TestDeployStack_InPlaceRolloutSucceedsOnceTheServiceIsHealthy(t *testing.T) {
	for _, tc := range inPlaceCases() {
		t.Run(tc.name, func(t *testing.T) {
			env := newInPlaceEnv(t, tc, cl("new-web", "web", "healthy"))

			if err := env.deploy(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			assertIDs(t, env.docker.ids(), map[string]string{"web": "new-web"})
			assertRestoreUps(t, env.docker.restoreUps())
			if got := env.state.hashesFor("app"); len(got) == 0 {
				t.Error("the applied change must be recorded")
			}
		})
	}
}

func TestDeployStack_InPlaceRolloutNeedsEveryContainerHealthy(t *testing.T) {
	for name, tc := range map[string]struct {
		web  []containerLine
		want string
	}{
		"no container":           {want: "no container appeared"},
		"finished with code 0":   {web: []containerLine{stopped("new-web", "web", "exited")}, want: "did not become healthy"},
		"one of two unhealthy":   {web: []containerLine{cl("web-1", "web", "healthy"), cl("web-2", "web", "unhealthy")}, want: "container web-2 is unhealthy"},
		"one of two not healthy": {web: []containerLine{cl("web-1", "web", "healthy"), stopped("web-2", "web", "exited")}, want: "did not become healthy"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newInPlaceEnv(t, inPlaceCases()[0], tc.web...)

			err := env.deploy()

			if !errors.Is(err, ErrRolledBack) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a rollback with %q", err, tc.want)
			}
		})
	}
}

func TestDeployStack_InPlaceRolloutHoldsAServiceStillStarting(t *testing.T) {
	env := newInPlaceEnv(t, inPlaceCases()[0], cl("new-web", "web", "starting"))
	env.d.rolloutTimeoutOverride = 0
	env.d.now = steppingClock(10 * time.Second)
	env.run.stack.Rollout.HealthTimeoutSeconds = 30

	err := env.deploy()

	if err == nil || !errors.Is(err, errStillStarting) || errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want a still-starting failure without a rollback", err)
	}
	for _, want := range []string{`"web" still starting after 30s`, "not rolled back", "rollout.health_timeout_seconds: 30 is below"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
	}
	if _, held := env.state.heldFor("app"); !held {
		t.Error("the undecided change must be held")
	}
	assertIDs(t, env.docker.ids(), map[string]string{"web": "new-web"})
	assertRestoreUps(t, env.docker.restoreUps())
}

// newInPlaceTwoServicesEnv is an include: stack whose whole-stack up replaces the rolled api and web and the included db by the given containers.
func newInPlaceTwoServicesEnv(t *testing.T, after ...containerLine) *failedRolloutEnv {
	t.Helper()
	env := newFailedRolloutEnv(t, rolloutTwoServicesCompose, "include:\n  - db.yml\n"+rolloutTwoServicesCompose, map[string]string{"web": "old-web", "api": "old-api"})
	writeFile(t, filepath.Join(filepath.Dir(env.run.composePath), "db.yml"), "services:\n  db:\n    image: postgres:16\n")
	env.run.stack.Rollout = &config.Rollout{Services: []string{"api", "web"}, HealthTimeoutSeconds: 30}
	env.d.rolloutTimeoutOverride = 0
	env.d.now = steppingClock(10 * time.Second)
	env.docker.recreates = map[string]bool{"web": true, "api": true}
	env.docker.failUp = func(args []string) error {
		if isDeployUp(args) {
			env.docker.containers = map[string][]containerLine{}
			for _, c := range after {
				env.docker.containers[c.Service] = append(env.docker.containers[c.Service], c)
			}
		}
		return nil
	}
	return env
}

func TestDeployStack_InPlaceRolloutRollsBackADecidedFailureBesideAStartingService(t *testing.T) {
	crashedDB := stopped("new-db", "db", "exited")
	crashedDB.ExitCode = 1
	healthyDB := cl("new-db", "db", "healthy")
	for _, tc := range []struct {
		name    string
		gateOff bool
		rolled  []string
		after   []containerLine
		want    string
	}{
		{name: "later rolled service unhealthy", gateOff: true, rolled: []string{"web", "api"},
			after: []containerLine{cl("new-web", "web", "starting"), cl("new-api", "api", "unhealthy"), healthyDB}, want: "container new-api is unhealthy"},
		{name: "earlier rolled service unhealthy", gateOff: true, rolled: []string{"api", "web"},
			after: []containerLine{cl("new-web", "web", "starting"), cl("new-api", "api", "unhealthy"), healthyDB}, want: "container new-api is unhealthy"},
		{name: "later rolled service missing", gateOff: true, rolled: []string{"web", "api"},
			after: []containerLine{cl("new-web", "web", "starting"), healthyDB}, want: `"api" did not become healthy within 30s`},
		{name: "gated included service crashed", rolled: []string{"web", "api"},
			after: []containerLine{cl("new-web", "web", "starting"), cl("new-api", "api", "healthy"), crashedDB}, want: "container new-db exited with code 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newInPlaceTwoServicesEnv(t, tc.after...)
			env.run.stack.Rollout.Services = tc.rolled
			if tc.gateOff {
				disabled := false
				env.run.stack.DeployHealthCheck = &config.HealthCheck{Enabled: &disabled}
			}

			err := env.deploy()

			if got := failureStatus(err); err == nil || got != events.StatusRolledBack {
				t.Fatalf("status = %q, err = %v, want rolled_back", got, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
			if _, held := env.state.heldFor("app"); !held {
				t.Error("the failed change must be held")
			}
			assertIDs(t, env.docker.ids(), map[string]string{"web": "restored-web", "api": "restored-api"})
		})
	}
}

func TestDeployStack_InPlaceRolloutSeesAHealthyServiceFailWhileAnotherStarts(t *testing.T) {
	env := newInPlaceTwoServicesEnv(t, cl("new-web", "web", "starting"), cl("new-api", "api", "healthy"))
	disabled := false
	env.run.stack.DeployHealthCheck = &config.HealthCheck{Enabled: &disabled}
	env.docker.runner.outputFn = func(_ int, args []string) ([]byte, error) {
		out, err := env.docker.list(args)
		if api := env.docker.containers["api"]; slices.Equal(afterDashes(args), []string{"api"}) && len(api) == 1 && api[0].ID == "new-api" {
			env.docker.containers["api"] = []containerLine{cl("new-api", "api", "unhealthy")} // healthy on the first read only
		}
		return out, err
	}

	err := env.deploy()

	if !errors.Is(err, ErrRolledBack) || !strings.Contains(err.Error(), "container new-api is unhealthy") {
		t.Fatalf("err = %v, want a rollback that names new-api", err)
	}
	assertIDs(t, env.docker.ids(), map[string]string{"web": "restored-web", "api": "restored-api"})
}

// The gate only looks for a decided failure here: a slow start must not fail on the post_deploy hook, nor turn into a success.
func TestDeployStack_InPlaceRolloutHoldsAStartingServiceWhateverTheGateSees(t *testing.T) {
	for name, healthyAtTheGate := range map[string]bool{"still starting": false, "healthy by then": true} {
		t.Run(name, func(t *testing.T) {
			env := newInPlaceTwoServicesEnv(t, cl("new-web", "web", "starting"), cl("new-api", "api", "healthy"), cl("new-db", "db", "healthy"))
			env.run.stack.Hooks.PostDeploy = []string{"smoke"}
			gateReads := 0
			env.docker.runner.outputFn = func(_ int, args []string) ([]byte, error) {
				if slices.Contains(args, "ps") && slices.Contains(args, "--all") && len(afterDashes(args)) == 0 {
					gateReads++
					if healthyAtTheGate {
						env.docker.containers["web"] = []containerLine{cl("new-web", "web", "healthy")}
					}
				}
				return env.docker.list(args)
			}

			err := env.deploy()

			if !errors.Is(err, errStillStarting) || errors.Is(err, ErrRolledBack) || !strings.Contains(err.Error(), `"web" still starting after 30s`) {
				t.Fatalf("err = %v, want web held as still starting", err)
			}
			if gateReads == 0 {
				t.Error("the gate must look at the whole stack")
			}
			if slices.ContainsFunc(env.docker.runner.calls, func(c runCall) bool { return slices.Contains(c.args, "smoke") }) {
				t.Error("the post_deploy hook must not run")
			}
			if _, held := env.state.heldFor("app"); !held {
				t.Error("the undecided change must be held")
			}
			assertIDs(t, env.docker.ids(), map[string]string{"web": "new-web", "api": "new-api", "db": "new-db"})
			assertRestoreUps(t, env.docker.restoreUps())
		})
	}
}

// --- profiles and the roll-forward ---------------------------------------------

// imageDocker models compose by image: an up replaces a container whose image differs, and one without names leaves out profiled services.
type imageDocker struct {
	composePath string
	containers  map[string][]imageContainer
	outcomes    map[string][]containerLine // by image, one per start, the last repeats
	starts      map[string]int
	tags        map[string]string // non-nil lets builds move tags: reference to image ID, others are their own ID
}

func (f *imageDocker) imageID(ref string) string { return cmp.Or(f.tags[ref], ref) }

// build moves the tag of every service it builds; unnamed, it leaves out profiled services.
func (f *imageDocker) build(args []string) error {
	content, err := os.ReadFile(f.composePath)
	if err != nil {
		return err
	}
	var file struct {
		Services map[string]struct {
			Image, Build string
			Profiles     []string
		}
	}
	if err := yaml.Unmarshal(content, &file); err != nil {
		return err
	}
	names := afterDashes(args)
	for name, svc := range file.Services {
		selected := slices.Contains(names, name) || names == nil && len(svc.Profiles) == 0
		if svc.Build == "" || !selected {
			continue
		}
		ref := os.ExpandEnv(svc.Image)
		f.tags[ref] = "built-" + ref
	}
	return nil
}

type imageContainer struct {
	containerLine
	image string
}

func (f *imageDocker) start(service, image string) imageContainer {
	c := containerLine{State: "running"}
	if o := f.outcomes[image]; len(o) > 0 {
		c = o[min(f.starts[image], len(o)-1)]
	}
	f.starts[image]++
	c.ID = fmt.Sprintf("%s#%d", image, f.starts[image])
	c.Name, c.Service = c.ID, service
	return imageContainer{c, image}
}

func (f *imageDocker) apply(args []string) error {
	if args[0] == "rm" {
		for service, cs := range f.containers {
			f.containers[service] = slices.DeleteFunc(cs, func(c imageContainer) bool { return c.ID == args[len(args)-1] })
		}
		return nil
	}
	if args[0] == "tag" {
		if f.tags == nil {
			return nil // this fake's images only move when a test lets builds move tags
		}
		f.tags[args[len(args)-1]] = args[len(args)-2]
		return nil
	}
	if slices.Contains(args, "build") && f.tags != nil {
		return f.build(args)
	}
	if !slices.Contains(args, "up") {
		return nil
	}
	paths := []string{f.composePath, filepath.Join(filepath.Dir(f.composePath), "compose.override.yml")}
	if slices.Contains(args, "-f") {
		paths = nil
		for i, arg := range args {
			if arg == "-f" {
				paths = append(paths, args[i+1])
			}
		}
	}
	images, names := map[string]string{}, afterDashes(args)
	for i := 0; i < len(paths); i++ {
		path := paths[i]
		content, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var file struct {
			Include  []string
			Services map[string]struct {
				Image    string
				Profiles []string
			}
		}
		if err := yaml.Unmarshal(content, &file); err != nil {
			return err
		}
		for _, include := range file.Include {
			paths = append(paths, filepath.Join(filepath.Dir(path), include))
		}
		for name, svc := range file.Services {
			images[name] = f.imageID(os.ExpandEnv(svc.Image))
			if afterDashes(args) == nil && len(svc.Profiles) == 0 {
				names = append(names, name)
			}
		}
	}
	if slices.Contains(args, "--remove-orphans") {
		maps.DeleteFunc(f.containers, func(service string, _ []imageContainer) bool { return images[service] == "" })
	}
	for _, name := range names {
		image, ok := images[name]
		if !ok {
			return fmt.Errorf("no such service: %s", name)
		}
		if slices.Contains(args, "--scale") {
			f.containers[name] = append(f.containers[name], f.start(name, image))
			continue
		}
		if cs := f.containers[name]; len(cs) != 1 || cs[0].image != image {
			f.containers[name] = []imageContainer{f.start(name, image)}
		}
	}
	return nil
}

func (f *imageDocker) output(args []string) ([]byte, error) {
	if args[0] == "inspect" {
		return []byte(strings.Repeat("null\n", len(afterDashes(args)))), nil // no container here has a healthcheck without reporting it
	}
	if args[0] == "image" {
		return []byte(f.imageID(args[len(args)-1]) + "\n"), nil
	}
	if i := slices.Index(args, "config"); i >= 0 && slices.Contains(args[i:], "json") {
		services, err := f.services(f.composePath, slices.Contains(args, "*"), afterDashes(args))
		if err != nil {
			return nil, err
		}
		for _, name := range afterDashes(args) {
			if services[name] == nil {
				return nil, dockerError("no such service: " + name)
			}
		}
		return json.Marshal(map[string]any{"services": services})
	}
	if !slices.Contains(args, "ps") {
		return nil, nil
	}
	var lines []containerLine
	for _, service := range slices.Sorted(maps.Keys(f.containers)) {
		if names := afterDashes(args); len(names) > 0 && !slices.Contains(names, service) {
			continue
		}
		for _, c := range f.containers[service] {
			lines = append(lines, c.containerLine)
		}
	}
	return psArray(lines...), nil
}

// services is what compose config reads from the file and the files it includes: profiled ones only when named or for every profile.
func (f *imageDocker) services(path string, allProfiles bool, named []string) (map[string]map[string]any, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file struct {
		Include  []string
		Services map[string]struct {
			Image, Build string
			Profiles     []string
			EnvFile      []string `yaml:"env_file"`
		}
	}
	if err := yaml.Unmarshal(content, &file); err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for name, svc := range file.Services {
		if !allProfiles && len(svc.Profiles) > 0 && !slices.Contains(named, name) {
			continue
		}
		for _, envFile := range svc.EnvFile {
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), envFile)); err != nil {
				return nil, dockerError("env file " + envFile + " not found")
			}
		}
		out[name] = map[string]any{"image": os.ExpandEnv(svc.Image)}
		if svc.Build != "" {
			out[name]["build"] = map[string]string{"context": svc.Build}
		}
	}
	for _, include := range file.Include {
		more, err := f.services(filepath.Join(filepath.Dir(path), include), allProfiles, named)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, more)
	}
	return out, nil
}

// dockerError is a failed docker command with its stderr, as the real runner reports it.
func dockerError(stderr string) error {
	return &command.ExitError{Err: errors.New("exit status 1"), Tail: []string{stderr}}
}

func (f *imageDocker) ids(service string) string {
	var ids []string
	for _, c := range f.containers[service] {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, ",")
}

// imageEnv is a stack at base whose clone holds next; an override that adds worker makes it deploy in place.
type imageEnv struct {
	*Deployer
	docker *imageDocker
	run    stackRun
	state  *persistedState
}

func newImageEnv(t *testing.T, base, next string, inPlace bool, outcomes map[string][]containerLine) *imageEnv {
	t.Helper()
	cr := &fakeCommitReader{files: map[string][]byte{}}
	d, runner, run := rolloutSetup(t, base, func(c *Config) { c.CommitReader = cr })
	cr.files["base-sha:"+run.composePath] = []byte(base)
	if inPlace {
		const override = "services:\n  worker:\n    image: worker:1\n"
		path := filepath.Join(filepath.Dir(run.composePath), "compose.override.yml")
		writeFile(t, path, override)
		cr.files["base-sha:"+path] = []byte(override)
	}
	docker := &imageDocker{composePath: run.composePath, containers: map[string][]imageContainer{}, outcomes: outcomes, starts: map[string]int{}}
	runner.failFn = func(_ string, args []string) error { return docker.apply(args) }
	runner.outputFn = func(_ int, args []string) ([]byte, error) { return docker.output(args) }
	env := &imageEnv{Deployer: d, docker: docker, run: run, state: newEmptyState()}
	cf, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	for name, svc := range cf.Services {
		docker.containers[name] = []imageContainer{{cl("old-"+name, name, "healthy"), os.ExpandEnv(svc.Image)}}
	}
	env.state.LastDeployedCommit = "base-sha"
	writeFile(t, run.composePath, next)
	return env
}

func (env *imageEnv) deploy() error {
	return env.deployStackIfChanged(context.Background(), env.run.stack, filepath.Dir(filepath.Dir(env.run.composePath)), "", nil, env.state)
}

func (env *imageEnv) assertHeldAs(t *testing.T, err error, want events.Status) {
	t.Helper()
	if got := failureStatus(err); err == nil || got != want {
		t.Fatalf("status = %q, err = %v, want %q", got, err, want)
	}
	if _, held := env.state.heldFor("app"); !held {
		t.Error("the failed change must be held")
	}
	if got := env.state.hashesFor("app"); len(got) != 0 {
		t.Errorf("recorded hashes = %v, want none", got)
	}
}

const (
	webAndDBBase = "services:\n  web:\n    image: web:1\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n  db:\n    image: db:1\n"
	profiledWeb  = "services:\n  web:\n    image: web:1\n    profiles: [edge]\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n"
)

func toVersion2(compose string) string { return strings.ReplaceAll(compose, ":1\n", ":2\n") }

func TestDeployStack_RollForwardNeedsTheRolledServicesHealthy(t *testing.T) {
	unhealthy, healthy := cl("", "", "unhealthy"), cl("", "", "healthy")
	finished, noHealth := stopped("", "", "exited"), cl("", "", "")
	for _, tc := range []struct {
		name     string
		inPlace  bool
		outcomes map[string][]containerLine
		wantErr  string // "" for a roll-forward that succeeds
	}{
		{name: "in place, exits 0 twice", inPlace: true, wantErr: "did not become healthy",
			outcomes: map[string][]containerLine{"web:2": {finished}, "web:1": {unhealthy}}},
		{name: "in place, no health value", inPlace: true, wantErr: "did not become healthy",
			outcomes: map[string][]containerLine{"web:2": {noHealth}, "web:1": {unhealthy}}},
		{name: "in place, unhealthy then exits 0", inPlace: true, wantErr: "did not become healthy",
			outcomes: map[string][]containerLine{"web:2": {unhealthy, finished}, "web:1": {unhealthy}}},
		{name: "in place, healthy on the second try", inPlace: true,
			outcomes: map[string][]containerLine{"web:2": {unhealthy, healthy}, "web:1": {unhealthy}}},
		{name: "rolling, db recovers but web exits 0", wantErr: "did not become healthy",
			outcomes: map[string][]containerLine{"web:2": {finished}, "db:2": {unhealthy, healthy}, "db:1": {unhealthy}}},
		{name: "rolling, db and web healthy on the second try",
			outcomes: map[string][]containerLine{"web:2": {healthy}, "db:2": {unhealthy, healthy}, "db:1": {unhealthy}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, webAndDBBase, toVersion2(webAndDBBase), tc.inPlace, tc.outcomes)

			err := env.deploy()

			if env.docker.starts["db:1"] == 0 {
				t.Fatal("the restore must run before the roll-forward")
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			env.assertHeldAs(t, err, events.StatusRolledBackUnhealthy)
			if _, forward, ok := strings.Cut(err.Error(), "roll-forward also failed"); !ok || !strings.Contains(forward, tc.wantErr) {
				t.Errorf("err = %v, want the roll-forward to fail with %q", err, tc.wantErr)
			}
		})
	}
}

func TestDeployStack_InPlaceRolloutReplacesAServiceBehindAnInactiveProfile(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		env := newImageEnv(t, profiledWeb, toVersion2(profiledWeb), true, map[string][]containerLine{"web:2": {cl("", "", "healthy")}})

		if err := env.deploy(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got := env.docker.ids("web"); got != "web:2#1" {
			t.Errorf("web runs %q, want the new version", got)
		}
	})
	t.Run("unhealthy", func(t *testing.T) {
		env := newImageEnv(t, profiledWeb, toVersion2(profiledWeb), true, map[string][]containerLine{"web:2": {cl("", "", "unhealthy")}, "web:1": {cl("", "", "healthy")}})

		err := env.deploy()

		env.assertHeldAs(t, err, events.StatusRolledBack)
		if got := env.docker.ids("web"); got != "web:1#1" {
			t.Errorf("web runs %q, want the restored version", got)
		}
	})
	t.Run("the base version has no such service", func(t *testing.T) {
		base := "services:\n  db:\n    image: db:1\n"
		env := newImageEnv(t, base, profiledWeb, true, map[string][]containerLine{"web:1": {cl("", "", "unhealthy")}})

		env.assertHeldAs(t, env.deploy(), events.StatusRolledBack)
		if got := env.docker.ids("web"); got != "" {
			t.Errorf("web runs %q, want it removed", got)
		}
	})
}

// With rollback off the failed version stays; the revert must replace it although compose leaves the service out of a plain up.
func TestDeployStack_RevertReplacesAFailedServiceBehindAnInactiveProfile(t *testing.T) {
	env := newImageEnv(t, profiledWeb, profiledWeb, true, map[string][]containerLine{"web:2": {cl("", "", "unhealthy")}, "web:1": {cl("", "", "healthy")}})
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	if err := env.deploy(); err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	writeFile(t, env.run.composePath, toVersion2(profiledWeb))
	if err := env.deploy(); !errors.Is(err, ErrNewVersionFailed) || env.docker.ids("web") != "web:2#1" {
		t.Fatalf("err = %v, web runs %q, want the failed version left running", err, env.docker.ids("web"))
	}

	writeFile(t, env.run.composePath, profiledWeb)
	if err := env.deploy(); err != nil {
		t.Fatalf("revert: %v", err)
	}

	if got := env.docker.ids("web"); got != "web:1#1" {
		t.Errorf("web runs %q, want the recorded version", got)
	}
}

func TestDeployStack_RollForwardReplacesARolledServiceBehindAnInactiveProfile(t *testing.T) {
	base := profiledWeb + "  db:\n    image: db:1\n"
	unhealthy, healthy := cl("", "", "unhealthy"), cl("", "", "healthy")
	env := newImageEnv(t, base, toVersion2(base), false, map[string][]containerLine{"web:2": {healthy}, "db:2": {unhealthy, healthy}, "db:1": {unhealthy}})

	if err := env.deploy(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := env.docker.ids("web"); got != "web:2#1" {
		t.Errorf("web runs %q, want the new version", got)
	}
}

// A changed network deploys the stack in place without a rollout, so the rolled service must be waited for there too.
func TestDeployStack_NetworkChangeNeedsTheRolledServiceHealthy(t *testing.T) {
	const plainWeb = "services:\n  web:\n    image: web:1\n    networks: [front]\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n  db:\n    image: db:1\nnetworks:\n  front: {}\n"
	profiled := strings.Replace(plainWeb, "    networks: [front]\n", "    networks: [front]\n    profiles: [edge]\n", 1)
	disabled := false
	gates := map[string]func(*config.Stack){
		"gate on":   func(*config.Stack) {},
		"gate off":  func(s *config.Stack) { s.DeployHealthCheck = &config.HealthCheck{Enabled: &disabled} },
		"on-demand": func(s *config.Stack) { s.OnDemandContainers = []string{"job"} },
	}
	crashed := stopped("", "", "exited")
	crashed.ExitCode = 1
	webs := []struct {
		name    string
		web     containerLine
		status  events.Status // "" for a success
		wantWeb string
	}{
		{"healthy", cl("", "", "healthy"), "", "web:2#1"},
		{"unhealthy", cl("", "", "unhealthy"), events.StatusRolledBack, "web:1#1"},
		{"exits 1", crashed, events.StatusRolledBack, "web:1#1"},
		{"exits 0", stopped("", "", "exited"), events.StatusRolledBack, "web:1#1"},
		{"no health value", cl("", "", ""), events.StatusRolledBack, "web:1#1"},
		{"starting", cl("", "", "starting"), events.StatusFailed, "web:2#1"},
	}
	for shape, base := range map[string]string{"plain": plainWeb, "inactive profile": profiled} {
		for gate, setGate := range gates {
			for _, tc := range webs {
				t.Run(shape+"/"+gate+"/"+tc.name, func(t *testing.T) {
					next := toVersion2(base) + "  default:\n    ipam:\n      config:\n        - subnet: 10.2.0.0/24\n"
					env := newImageEnv(t, base, next, false, map[string][]containerLine{"web:2": {tc.web}, "web:1": {cl("", "", "healthy")}})
					env.state.PossiblyRunning = map[string][]string{"app": {"base-sha"}}
					env.repoDir = filepath.Dir(filepath.Dir(env.run.composePath))
					env.now = steppingClock(10 * time.Second)
					setGate(&env.run.stack)

					err := env.deploy()

					if !slices.Contains(upLines(env.runner.(*recordingRunner).calls), "compose up -d --remove-orphans --force-recreate -- db web") {
						t.Fatal("the changed network must recreate the stack in place")
					}
					if got := env.docker.ids("web"); got != tc.wantWeb {
						t.Errorf("web runs %q, want %q", got, tc.wantWeb)
					}
					if tc.status != "" {
						env.assertHeldAs(t, err, tc.status)
						return
					}
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if len(env.state.hashesFor("app")) == 0 {
						t.Error("the applied change must be recorded")
					}
				})
			}
		}
	}
}

const (
	webAndProfiledJob = "services:\n  web:\n    image: web:1\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n  job:\n    image: job:1\n    profiles: [batch]\n"
)

// A rollout ups job by name, so every later up of the stack must name it too: compose leaves it out of an unnamed one.
func TestDeployStack_RollbackRestoresANonRolledServiceBehindAnInactiveProfile(t *testing.T) {
	for shape, inPlace := range map[string]bool{"rolling": false, "in place": true} {
		t.Run(shape, func(t *testing.T) {
			env := newImageEnv(t, webAndProfiledJob, toVersion2(webAndProfiledJob), inPlace, map[string][]containerLine{"web:2": {cl("", "", "healthy")}, "web:1": {cl("", "", "healthy")}})
			env.docker.containers["job"] = []imageContainer{{cl("job-new", "job", "healthy"), "job:2"}}
			env.run.stack.Hooks.PostDeploy = []string{"false"}
			env.runner.(*recordingRunner).failFn = func(_ string, args []string) error {
				if args[0] == "-c" {
					return errors.New("hook failed")
				}
				return env.docker.apply(args)
			}

			env.assertHeldAs(t, env.deploy(), events.StatusRolledBack)

			if got := env.docker.ids("job"); got != "job:1#1" {
				t.Errorf("job runs %q, want the restored version", got)
			}
		})
	}
}

func TestDeployStack_RevertReplacesANonRolledServiceBehindAnInactiveProfile(t *testing.T) {
	for shape, inPlace := range map[string]bool{"rolling": false, "in place": true} {
		t.Run(shape, func(t *testing.T) {
			env := newImageEnv(t, webAndProfiledJob, webAndProfiledJob, inPlace, map[string][]containerLine{"web:1": {cl("", "", "healthy")}})
			env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
			if err := env.deploy(); err != nil {
				t.Fatalf("first deploy: %v", err)
			}
			env.docker.containers["job"] = []imageContainer{{cl("job-new", "job", "healthy"), "job:2"}}
			env.state.PossiblyRunning = map[string][]string{"app": {"new-sha"}}

			if err := env.deploy(); err != nil {
				t.Fatalf("revert: %v", err)
			}

			if got := env.docker.ids("job"); got != "job:1#1" {
				t.Errorf("job runs %q, want the recorded version", got)
			}
		})
	}
}

func TestHealStack_UpsAServiceBehindAnInactiveProfile(t *testing.T) {
	env := newImageEnv(t, webAndProfiledJob, webAndProfiledJob, false, map[string][]containerLine{"web:1": {cl("", "", "healthy")}})
	if err := env.deploy(); err != nil {
		t.Fatalf("deploy: %v", err)
	}
	if err := saveDeployState(env.stateDir, env.state); err != nil {
		t.Fatal(err)
	}
	delete(env.docker.containers, "job")
	cfg := &config.Config{StacksBaseDir: filepath.Dir(filepath.Dir(env.run.composePath)), Stacks: []config.Stack{env.run.stack}}

	if ran, err := env.HealStack(context.Background(), cfg, "app", nil); !ran || err != nil {
		t.Fatalf("HealStack = ran=%v err=%v, want ran with no error", ran, err)
	}

	if got := env.docker.ids("job"); got != "job:1#1" {
		t.Errorf("job runs %q, want the recorded version", got)
	}
}

func TestStackRun_WholeUpServices(t *testing.T) {
	const main = "services:\n  web:\n    image: web:1\n  job:\n    image: job:1\n    profiles: [batch]\n"
	for _, tc := range []struct {
		name         string
		main, extra  string // "" for no such file
		untouched    map[string]bool
		want         []string
		wantComplete bool
	}{
		{name: "compose file only", main: main, want: []string{"job", "web"}, wantComplete: true},
		{name: "an untouched service is left alone", main: main, untouched: map[string]bool{"web": true}, want: []string{"job"}, wantComplete: true},
		{name: "extra file overrides a known service", main: main, extra: "services:\n  web:\n    image: web:2\n", want: []string{"job", "web"}, wantComplete: true},
		{name: "extra file adds a service", main: main, extra: "services:\n  worker:\n    image: worker:1\n", want: []string{"job", "web"}},
		{name: "rolled service declared by the extra file", main: "services:\n  db:\n    image: db:1\n", extra: "services:\n  web:\n    image: web:1\n", want: []string{"db", "web"}},
		{name: "extra file includes", main: main, extra: "include:\n  - db.yml\n", want: []string{"job", "web"}},
		{name: "extra file unreadable", main: main, extra: "services: [", want: []string{"job", "web"}},
		{name: "compose file unreadable", main: "services: [", extra: "services:\n  web:\n    image: web:1\n  db:\n    image: db:1\n", want: []string{"web"}},
		{name: "no services", main: "services: {}\n", wantComplete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			run := stackRun{stack: config.Stack{Name: "app", Rollout: &config.Rollout{Services: []string{"web"}}}, composePath: filepath.Join(dir, "docker-compose.yml"), untouched: tc.untouched}
			writeFile(t, run.composePath, tc.main)
			if tc.extra != "" {
				run.extraComposeFiles = []string{filepath.Join(dir, "extra.yml")}
				writeFile(t, run.extraComposeFiles[0], tc.extra)
			}

			got, complete := run.wholeUpServices()

			if !slices.Equal(got, tc.want) || complete != tc.wantComplete {
				t.Errorf("wholeUpServices() = %q, %v, want %q, %v", got, complete, tc.want, tc.wantComplete)
			}
		})
	}
}

// buildAndUpLines returns the compose build and up commands in call order.
func buildAndUpLines(calls []runCall) []string {
	var out []string
	for _, argv := range dockerArgv(calls) {
		if slices.Contains(argv, "build") || slices.Contains(argv, "up") {
			out = append(out, strings.Join(argv[slices.IndexFunc(argv, func(a string) bool { return a == "build" || a == "up" }):], " "))
		}
	}
	return out
}

const (
	profiledBuildWeb = "services:\n  web:\n    build: .\n    image: web:1\n    profiles: [edge]\n    healthcheck:\n      test: [\"CMD\", \"true\"]\n"
	plainDB          = "  db:\n    image: db:1\n"
)

func TestDeployStack_BuildsTheNamedRolloutServicesBehindAnInactiveProfileBeforeUppingThem(t *testing.T) {
	for _, tc := range []struct {
		name, compose string
		inPlace       bool
		override      string // build sections of an auto-loaded override
		wantBuilds    []string
	}{
		{name: "rolling", compose: profiledBuildWeb + plainDB,
			wantBuilds: []string{"build --pull", "build --pull -- web"}},
		{name: "a service that is not rolled is not built by name", compose: profiledBuildWeb + "  db:\n    build: .\n    image: db:1\n    profiles: [edge]\n",
			wantBuilds: []string{"build --pull", "build --pull -- web"}},
		{name: "in place", compose: profiledBuildWeb, inPlace: true,
			wantBuilds: []string{"build --pull", "build --pull -- web"}},
		{name: "the override adds the build", compose: profiledWeb, override: "services:\n  web:\n    build: .\n    image: web:2\n",
			wantBuilds: []string{"build --pull", "build --pull -- web"}},
		{name: "nothing builds", compose: profiledWeb + plainDB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, tc.compose, toVersion2(tc.compose), tc.inPlace, map[string][]containerLine{"web:2": {cl("", "", "healthy")}})
			if tc.override != "" {
				writeFile(t, filepath.Join(filepath.Dir(env.run.composePath), "compose.override.yml"), tc.override)
			}

			if err := env.deploy(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			lines := buildAndUpLines(env.runner.(*recordingRunner).calls)
			firstUp := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "up ") })
			if firstUp < 0 {
				t.Fatalf("no up in %q", lines)
			}
			if got := lines[:firstUp]; !slices.Equal(got, tc.wantBuilds) {
				t.Errorf("builds before the first up = %q, want %q", got, tc.wantBuilds)
			}
		})
	}
}

// A stack without rollout names no service in up, so compose builds all it will start.
func TestDeployStack_BuildsOnceWithoutARollout(t *testing.T) {
	env := newImageEnv(t, profiledBuildWeb, toVersion2(profiledBuildWeb), false, nil)
	env.run.stack.Rollout = nil

	if err := env.deploy(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"build --pull", "up -d --remove-orphans"}
	if got := buildAndUpLines(env.runner.(*recordingRunner).calls); !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

// The recorded version's build must replace the held one's also for a service only the named up starts (ADR-0068).
func TestDeployStack_RevertRebuildsARolledServiceBehindAnInactiveProfile(t *testing.T) {
	env := newImageEnv(t, profiledBuildWeb, profiledBuildWeb, true, map[string][]containerLine{"web:2": {cl("", "", "unhealthy")}, "web:1": {cl("", "", "healthy")}})
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	if err := env.deploy(); err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	writeFile(t, env.run.composePath, toVersion2(profiledBuildWeb))
	if err := env.deploy(); !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("err = %v, want the failed version held", err)
	}
	runner := env.runner.(*recordingRunner)
	seen := len(runner.calls)

	writeFile(t, env.run.composePath, profiledBuildWeb)
	if err := env.deploy(); err != nil {
		t.Fatalf("revert: %v", err)
	}

	want := []string{"up -d --remove-orphans --build", "up -d --no-deps --build -- web"}
	if got := buildAndUpLines(runner.calls[seen:]); !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

func TestDeployStack_FailedBuildOfTheNamedRolloutServicesStartsNothing(t *testing.T) {
	env := newImageEnv(t, profiledBuildWeb, toVersion2(profiledBuildWeb), false, nil)
	runner := env.runner.(*recordingRunner)
	boom := errors.New("boom")
	runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "build") && afterDashes(args) != nil {
			return boom
		}
		return nil
	}

	err := env.deploy()

	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "docker compose build") {
		t.Fatalf("err = %v, want the failed build", err)
	}
	if ups := upLines(runner.calls); len(ups) != 0 {
		t.Errorf("ups = %q, want none", ups)
	}
}

// A bootstrap run refreshes no base image, also not in the named build.
func TestDeployStack_BootstrapNamedBuildDoesNotPull(t *testing.T) {
	env := newImageEnv(t, profiledBuildWeb, toVersion2(profiledBuildWeb), false, map[string][]containerLine{"web:2": {cl("", "", "healthy")}})
	env.bootstrapRun = true

	if err := env.deploy(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"build", "build -- web"}
	if got := buildAndUpLines(env.runner.(*recordingRunner).calls); len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Errorf("commands = %q, want them to start with %q", got, want)
	}
}

// revertEnv deploys base, then a next version whose rolled web stays unhealthy with rollback off, then puts base back in the clone.
func revertEnv(t *testing.T, base, next string) *imageEnv {
	t.Helper()
	env := newImageEnv(t, base, base, false, map[string][]containerLine{"web:2": {cl("", "", "unhealthy")}, "web:1": {cl("", "", "healthy")}})
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	if err := env.deploy(); err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	writeFile(t, env.run.composePath, next)
	if err := env.deploy(); !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("err = %v, want the failed version held", err)
	}
	writeFile(t, env.run.composePath, base)
	return env
}

// reload puts the state through state.yaml, as a restart between the failure and the revert does.
func (env *imageEnv) reload(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := saveDeployState(dir, env.state); err != nil {
		t.Fatal(err)
	}
	state, err := loadPersistedDeployState(dir, env.state.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	env.state = state
}

// The revert rebuilds what the failed deploy built by name, whatever rollout says by then.
func TestDeployStack_RevertRebuildsWhatTheFailedDeployBuiltByName(t *testing.T) {
	plainDBBuild := "  db:\n    build: .\n    image: db:1\n    profiles: [edge]\n"
	imageOnly := strings.Replace(profiledBuildWeb, "    build: .\n", "", 1)
	for _, tc := range []struct {
		name, base, next string
		rollout          *config.Rollout
		want             []string
	}{
		{name: "rollout unchanged, a profiled service that is not rolled", base: profiledBuildWeb + plainDBBuild,
			rollout: &config.Rollout{Services: []string{"web"}},
			want:    []string{"up -d --remove-orphans --build -- db web"}},
		{name: "rollout removed, the profiled service that was not rolled stays unnamed", base: profiledBuildWeb + plainDBBuild,
			want: []string{"up -d --remove-orphans --build", "up -d --no-deps --build -- web"}},
		{name: "another service rolled now", base: profiledBuildWeb + plainDB, rollout: &config.Rollout{Services: []string{"db"}},
			want: []string{"up -d --remove-orphans --build -- db web"}},
		{name: "only the failed version builds", base: imageOnly, next: toVersion2(profiledBuildWeb),
			rollout: &config.Rollout{Services: []string{"web"}},
			want:    []string{"up -d --remove-orphans --build -- web"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := tc.next
			if next == "" {
				next = strings.Replace(tc.base, "web:1", "web:2", 1)
			}
			env := revertEnv(t, tc.base, next)
			env.run.stack.Rollout = tc.rollout
			env.reload(t)
			runner := env.runner.(*recordingRunner)
			seen := len(runner.calls)

			if err := env.deploy(); err != nil {
				t.Fatalf("revert: %v", err)
			}

			if got := buildAndUpLines(runner.calls[seen:]); !slices.Equal(got, tc.want) {
				t.Errorf("commands = %q, want %q", got, tc.want)
			}
			if got := env.state.NamedBuilds["app"]; len(got) != 0 {
				t.Errorf("named builds = %v, want none after the converge", got)
			}
		})
	}
}

// settle converges a reverted stack whose failed deploy built web by name.
func settle(t *testing.T, env *imageEnv) error {
	t.Helper()
	env.state.NamedBuilds = map[string][]string{"app": {"web"}}
	env.state.hold("app", heldChange{Fingerprint: "failed"})
	cf, err := parseComposeFile(env.run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	run := env.run
	run.effective = cf
	_, err = env.settleReverted(context.Background(), stackPrep{run: run, compose: cf}, env.state)
	return err
}

// Neither include: nor an override keeps a revert held: the recorded version comes up, and compose says what else to rebuild.
func TestSettleReverted_AsksComposeForABuiltServiceItCannotRead(t *testing.T) {
	included := "include:\n  - more.yml\nservices:\n" + plainDB
	moreWeb := "services:\n  web:\n    build: .\n    image: web:1\n    profiles: [edge]\n"
	moreExtra := "services:\n  extra:\n    image: extra:1\n"
	for _, tc := range []struct {
		name, compose, more, override string
		rollout                       *config.Rollout
		want                          []string
	}{
		{name: "declared through include", compose: included, more: moreWeb,
			want: []string{"up -d --remove-orphans --build", "up -d --no-deps --build -- web"}},
		{name: "declared through include, still rolled", compose: included, more: moreWeb, rollout: &config.Rollout{Services: []string{"web"}},
			want: []string{"up -d --remove-orphans --build", "up -d --no-deps --build -- db", "up -d --no-deps --build -- web"}},
		{name: "include without it", compose: included, more: moreExtra,
			want: []string{"up -d --remove-orphans --build"}},
		{name: "override adds another service", compose: "services:\n" + plainDB, override: moreExtra,
			want: []string{"up -d --remove-orphans --build"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, "services:\n"+plainDB, tc.compose, false, nil)
			env.run.stack.Rollout = tc.rollout
			dir := filepath.Dir(env.run.composePath)
			if tc.more != "" {
				writeFile(t, filepath.Join(dir, "more.yml"), tc.more)
			}
			if tc.override != "" {
				writeFile(t, overridePaths(dir)[0], tc.override)
			}

			if err := settle(t, env); err != nil {
				t.Fatalf("converge: %v", err)
			}

			if got := buildAndUpLines(env.runner.(*recordingRunner).calls); !slices.Equal(got, tc.want) {
				t.Errorf("commands = %q, want %q", got, tc.want)
			}
			if _, held := env.state.heldFor("app"); held {
				t.Error("the hold must be released")
			}
		})
	}
}

func TestSettleReverted_KeepsTheHoldWhenARebuildStepFails(t *testing.T) {
	included := "include:\n  - more.yml\nservices:\n" + plainDB
	errDocker := errors.New("docker is down")
	for _, tc := range []struct {
		name string
		fail func(env *imageEnv)
	}{
		{name: "compose cannot list the services", fail: func(env *imageEnv) {
			env.runner.(*recordingRunner).outputFn = func(_ int, args []string) ([]byte, error) {
				if slices.Contains(args, "config") {
					return nil, errDocker
				}
				return env.docker.output(args)
			}
		}},
		{name: "the earlier image cannot be tagged back", fail: func(env *imageEnv) {
			env.state.ReplacedImages = map[string]map[string]string{"app": {"web:1": "sha-before"}}
			env.runner.(*recordingRunner).failFn = func(_ string, args []string) error {
				if args[0] == "tag" {
					return errDocker
				}
				return env.docker.apply(args)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, "services:\n"+plainDB, included, false, nil)
			writeFile(t, filepath.Join(filepath.Dir(env.run.composePath), "more.yml"), "services:\n  web:\n    image: web:1\n")
			tc.fail(env)

			err := settle(t, env)

			if !errors.Is(err, errReleaseConverge) || !errors.Is(err, errDocker) {
				t.Fatalf("err = %v, want the failed step", err)
			}
			if _, held := env.state.heldFor("app"); !held {
				t.Error("the hold must stay")
			}
		})
	}
}

// Without the references a revert could not restore them, so nothing is built.
func TestDeployStack_BuildsNothingWhenComposeCannotNameTheImages(t *testing.T) {
	errDocker := errors.New("docker is down")
	env := newImageEnv(t, profiledBuildWeb, toVersion2(profiledBuildWeb), false, nil)
	runner := env.runner.(*recordingRunner)
	runner.outputFn = func(_ int, args []string) ([]byte, error) {
		if slices.Contains(args, "config") {
			return nil, errDocker
		}
		return env.docker.output(args)
	}

	err := env.deploy()

	if !errors.Is(err, errDocker) {
		t.Fatalf("err = %v, want the failed read", err)
	}
	if got := buildAndUpLines(runner.calls); len(got) != 0 {
		t.Errorf("commands = %q, want none", got)
	}
}

// A pruned earlier image keeps the hold only if the recorded version cannot build it again.
func TestSettleReverted_APrunedEarlierImage(t *testing.T) {
	imageOnly := strings.Replace(profiledBuildWeb, "    build: .\n", "", 1)
	for _, tc := range []struct {
		name, compose string
		wantHeld      bool
	}{
		{name: "the recorded version builds it", compose: profiledBuildWeb},
		{name: "the recorded version does not build it", compose: imageOnly, wantHeld: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, tc.compose, tc.compose, false, nil)
			env.state.ReplacedImages = map[string]map[string]string{"app": {"web:1": "sha-pruned"}}
			env.runner.(*recordingRunner).failFn = func(_ string, args []string) error {
				if args[0] == "tag" {
					return dockerError("Error response from daemon: No such image: sha-pruned")
				}
				return env.docker.apply(args)
			}

			err := settle(t, env)

			if _, held := env.state.heldFor("app"); held != tc.wantHeld || (err != nil) != tc.wantHeld {
				t.Errorf("held = %v, err = %v, want held %v", held, err, tc.wantHeld)
			}
		})
	}
}

// docker tag cannot write a digest reference, so none is recorded to be tagged back.
func TestDeployStack_RecordsNoDigestReference(t *testing.T) {
	pinned := strings.Replace(profiledBuildWeb, "web:1", "web:1@sha256:abc", 1)
	env := newImageEnv(t, pinned, pinned, false, nil)
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	env.runner.(*recordingRunner).errOnCommand = "build"

	if err := env.deploy(); err == nil {
		t.Fatal("the build must fail")
	}

	if got := env.state.NamedBuilds["app"]; !slices.Equal(got, []string{"web"}) {
		t.Fatalf("named builds = %v, want web", got)
	}
	if got := env.state.ReplacedImages["app"]; len(got) != 0 {
		t.Errorf("replaced images = %v, want none", got)
	}
}

// A neighbour may run the tag that the named build of a never started service moves.
func TestDeployStack_RevertRestoresTheTagOfAServiceThatNeverRan(t *testing.T) {
	worker := "  worker:\n    image: web:1\n"
	imageOnly := strings.Replace(profiledBuildWeb, "    build: .\n", "", 1)
	env := newImageEnv(t, imageOnly+worker, imageOnly+worker, false, nil)
	delete(env.docker.containers, "web")
	rollout := env.run.stack.Rollout
	env.run.stack.Rollout = nil
	if err := env.deploy(); err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	writeFile(t, env.run.composePath, profiledBuildWeb+worker)
	env.run.stack.Rollout = rollout
	env.docker.tags = map[string]string{}
	runner := env.runner.(*recordingRunner)
	runner.failFn = func(_ string, args []string) error {
		if err := env.docker.apply(args); err != nil {
			return err
		}
		if slices.Contains(args, "build") && slices.Contains(args, "web") {
			return errors.New("build failed")
		}
		return nil
	}
	if err := env.deploy(); err == nil {
		t.Fatal("the named build must fail")
	}
	if got := env.state.NamedBuilds["app"]; len(got) != 0 {
		t.Fatalf("named builds = %v, want none: web never ran", got)
	}
	writeFile(t, env.run.composePath, imageOnly+worker)
	env.run.stack.Rollout = nil
	env.state.hold("app", heldChange{Fingerprint: "failed"})
	runner.failFn = func(_ string, args []string) error { return env.docker.apply(args) }

	if err := env.deploy(); err != nil {
		t.Fatalf("revert: %v", err)
	}

	if got := env.docker.imageID("web:1"); got != "web:1" {
		t.Errorf("web:1 names %q, want the image from before the failed build", got)
	}
}

// What a revert needs must be known before anything is built; only a missing image is nothing to know.
func TestDeployStack_BuildsOnlyWhenItKnowsWhatARevertNeeds(t *testing.T) {
	for _, tc := range []struct {
		name, failing, stderr string
		wantBuild             bool
	}{
		{name: "compose ps fails", failing: "ps", stderr: "cannot connect to the Docker daemon"},
		{name: "image inspect fails", failing: "image", stderr: "cannot connect to the Docker daemon"},
		{name: "there is no image yet", failing: "image", stderr: "Error response from daemon: No such image: web:1", wantBuild: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, profiledBuildWeb, toVersion2(profiledBuildWeb), false, nil)
			runner := env.runner.(*recordingRunner)
			errDocker := dockerError(tc.stderr)
			runner.outputFn = func(_ int, args []string) ([]byte, error) {
				if slices.Contains(args, tc.failing) {
					return nil, errDocker
				}
				return env.docker.output(args)
			}

			err := env.deploy()

			built := slices.ContainsFunc(buildAndUpLines(runner.calls), func(line string) bool { return strings.HasPrefix(line, "build") })
			if built != tc.wantBuild {
				t.Errorf("built = %v (err %v), want %v", built, err, tc.wantBuild)
			}
			if !tc.wantBuild && !errors.Is(err, errDocker) {
				t.Errorf("err = %v, want the failed docker call", err)
			}
		})
	}
}

// Another inactive service compose cannot load must not stop a deploy.
func TestDeployStack_ResolvesOnlyTheNamedServicesProfiles(t *testing.T) {
	broken := "  broken:\n    image: b:1\n    profiles: [off]\n    env_file: [missing.env]\n"
	env := newImageEnv(t, profiledBuildWeb+broken, toVersion2(profiledBuildWeb)+broken, false, map[string][]containerLine{"web:2": {cl("", "", "healthy")}})
	delete(env.docker.containers, "broken")

	if err := env.deploy(); err != nil {
		t.Fatalf("deploy: %v", err)
	}
}

// A revert must not start a service that never ran, whether or not the recorded version builds it.
func TestDeployStack_RevertDoesNotStartAServiceThatNeverRan(t *testing.T) {
	imageOnly := strings.Replace(profiledBuildWeb, "    build: .\n", "", 1)
	for _, tc := range []struct {
		name, base string
		want       []string
	}{
		{name: "the recorded version builds it", base: profiledBuildWeb, want: []string{"up -d --remove-orphans --build"}},
		{name: "the recorded version does not build it", base: imageOnly, want: []string{"up -d --remove-orphans"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newImageEnv(t, tc.base+plainDB, tc.base+plainDB, false, nil)
			delete(env.docker.containers, "web")
			rollout := env.run.stack.Rollout
			env.run.stack.Rollout = nil
			if err := env.deploy(); err != nil {
				t.Fatalf("first deploy: %v", err)
			}
			writeFile(t, env.run.composePath, toVersion2(profiledBuildWeb)+plainDB)
			env.run.stack.Rollout = rollout
			env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
			runner := env.runner.(*recordingRunner)
			runner.failFn = func(_ string, args []string) error {
				if slices.Contains(args, "build") && slices.Contains(args, "web") {
					return errors.New("build failed")
				}
				return env.docker.apply(args)
			}
			if err := env.deploy(); err == nil {
				t.Fatal("the named build must fail")
			}
			writeFile(t, env.run.composePath, tc.base+plainDB)
			env.run.stack.Rollout = nil
			seen := len(runner.calls)

			if err := env.deploy(); err != nil {
				t.Fatalf("revert: %v", err)
			}

			if got := buildAndUpLines(runner.calls[seen:]); !slices.Equal(got, tc.want) {
				t.Errorf("commands = %q, want %q", got, tc.want)
			}
			if _, held := env.state.heldFor("app"); held {
				t.Error("the hold must be released")
			}
		})
	}
}

func unprofiled(compose string) string {
	return strings.Replace(compose, "    profiles: [edge]\n", "", 1)
}

func interpolated(compose string) string {
	return strings.Replace(compose, "web:1", "web:${WEB_TAG}", 1)
}

// The failed build took over the tag of a version that does not build; the revert puts the earlier image back.
func TestDeployStack_RevertRunsTheImageFromBeforeTheFailedBuild(t *testing.T) {
	imageOnly := strings.Replace(profiledBuildWeb, "    build: .\n", "", 1)
	api := func(tag string) string {
		return strings.NewReplacer("web:1", "api:"+tag, "  web:", "  api:").Replace(imageOnly)
	}
	for _, tc := range []struct {
		name, base, next string
		rolled           []string
		again            string // a second failed version, before the revert
		failedBuild      bool   // the build moves the tag and then fails, so nothing is upped
	}{
		{name: "the canary stays unhealthy", base: imageOnly, next: profiledBuildWeb, rolled: []string{"web"}},
		{name: "the unnamed build moves the tag", base: unprofiled(imageOnly), next: unprofiled(profiledBuildWeb), rolled: []string{"web"}},
		{name: "the unnamed build fails after moving the tag", base: unprofiled(imageOnly), next: unprofiled(profiledBuildWeb),
			rolled: []string{"web"}, failedBuild: true},
		{name: "an interpolated reference", base: interpolated(imageOnly), next: interpolated(profiledBuildWeb), rolled: []string{"web"}},
		{name: "a second failed deploy", base: imageOnly, next: profiledBuildWeb, rolled: []string{"web"},
			again: profiledBuildWeb + plainDB},
		{name: "already switched when a later canary fails", base: imageOnly + strings.TrimPrefix(api("1"), "services:\n"),
			next: profiledBuildWeb + strings.TrimPrefix(api("2"), "services:\n"), rolled: []string{"web", "api"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unhealthy := "built-web:1"
			if len(tc.rolled) > 1 {
				unhealthy = "api:2"
			}
			outcomes := map[string][]containerLine{"web:1": {cl("", "", "healthy")}, "built-web:1": {cl("", "", "healthy")}, "api:1": {cl("", "", "healthy")}}
			outcomes[unhealthy] = []containerLine{cl("", "", "unhealthy")}
			t.Setenv("WEB_TAG", "1")
			env := newImageEnv(t, tc.base, tc.base, false, outcomes)
			env.docker.tags = map[string]string{}
			env.run.stack.Rollout = &config.Rollout{Services: tc.rolled}
			env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
			if err := env.deploy(); err != nil {
				t.Fatalf("first deploy: %v", err)
			}
			env.docker.tags = map[string]string{} // the first deploy's build made web:1 what runs
			writeFile(t, env.run.composePath, tc.next)
			runner := env.runner.(*recordingRunner)
			errBuild := errors.New("build failed")
			want := ErrNewVersionFailed
			if tc.failedBuild {
				want = errBuild
				runner.failFn = func(_ string, args []string) error {
					if err := env.docker.apply(args); err != nil {
						return err
					}
					if slices.Contains(args, "build") {
						return errBuild
					}
					return nil
				}
			}
			if err := env.deploy(); !errors.Is(err, want) {
				t.Fatalf("err = %v, want %v", err, want)
			}
			runner.failFn = func(_ string, args []string) error { return env.docker.apply(args) }
			if tc.again != "" {
				writeFile(t, env.run.composePath, tc.again)
				if err := env.deploy(); !errors.Is(err, ErrNewVersionFailed) {
					t.Fatalf("second err = %v, want the failed version held", err)
				}
			}
			writeFile(t, env.run.composePath, tc.base)
			env.reload(t)
			env.state.hold("app", heldChange{Fingerprint: "failed"})

			if err := env.deploy(); err != nil {
				t.Fatalf("revert: %v", err)
			}

			if got := env.docker.imageID("web:1"); got != "web:1" {
				t.Errorf("web:1 names %q, want the image from before the failed build", got)
			}
			if got := env.docker.containers["web"]; len(got) != 1 || got[0].image != "web:1" {
				t.Errorf("web = %+v, want one container on web:1", got)
			}
			if got := env.state.ReplacedImages["app"]; len(got) != 0 {
				t.Errorf("replaced images = %v, want none after the converge", got)
			}
		})
	}
}

// An override adds a service, so the named up follows the plain one and must build too.
func TestSettleReverted_RebuildsByNameBesideAnOverrideService(t *testing.T) {
	env := newImageEnv(t, profiledBuildWeb, profiledBuildWeb, false, nil)
	env.state.NamedBuilds = map[string][]string{"app": {"web"}}
	writeFile(t, overridePaths(filepath.Dir(env.run.composePath))[0], "services:\n  extra:\n    image: extra:1\n")
	cf, err := parseComposeFile(env.run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	run := env.run
	run.effective = cf

	if _, err := env.settleReverted(context.Background(), stackPrep{run: run, compose: cf}, env.state); err != nil {
		t.Fatalf("converge: %v", err)
	}

	want := []string{"up -d --remove-orphans --build", "up -d --no-deps --build -- web"}
	if got := buildAndUpLines(env.runner.(*recordingRunner).calls); !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

func TestDeployStack_SuccessForgetsTheNamedBuilds(t *testing.T) {
	env := newImageEnv(t, profiledBuildWeb, toVersion2(profiledBuildWeb), false, map[string][]containerLine{"web:2": {cl("", "", "healthy")}})
	env.state.NamedBuilds = map[string][]string{"app": {"web"}}

	if err := env.deploy(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := env.state.NamedBuilds["app"]; len(got) != 0 {
		t.Errorf("named builds = %v, want none", got)
	}
}

func TestForgetStack_DropsNamedBuilds(t *testing.T) {
	state := newEmptyState()
	state.NamedBuilds = map[string][]string{"app": {"web"}, "db": {"db"}}

	state.forgetStack("app")

	if want := map[string][]string{"db": {"db"}}; !reflect.DeepEqual(state.NamedBuilds, want) {
		t.Errorf("named builds = %v, want %v", state.NamedBuilds, want)
	}
}

// A stack without rollout names nothing, records nothing and reads nothing new: deploy, rollback and revert.
func TestDeployStack_WithoutARolloutTheCommandsAreUnchanged(t *testing.T) {
	base := profiledBuildWeb + "  db:\n    build: .\n    image: db:1\n"
	env := newImageEnv(t, base, base, false, map[string][]containerLine{"db:2": {cl("", "", "unhealthy")}, "db:1": {cl("", "", "healthy")}})
	env.run.stack.Rollout = nil
	runner := env.runner.(*recordingRunner)

	if err := env.deploy(); err != nil {
		t.Fatalf("first deploy: %v", err)
	}
	writeFile(t, env.run.composePath, toVersion2(base))
	if err := env.deploy(); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want a rollback", err)
	}
	writeFile(t, env.run.composePath, base)
	if err := env.deploy(); err != nil {
		t.Fatalf("revert: %v", err)
	}

	var got []string
	for _, argv := range dockerArgv(runner.calls) {
		got = append(got, argvWithoutFiles(argv))
	}
	want := []string{
		"compose build --pull", "compose up -d --remove-orphans", // deploy
		"compose build --pull", "compose up -d --remove-orphans", // failed deploy
		"compose up -d --remove-orphans",         // rollback
		"compose up -d --remove-orphans --build", // revert
	}
	if !slices.Equal(got, want) {
		t.Errorf("commands = %q, want %q", got, want)
	}
}

// argvWithoutFiles drops the -f and --project-directory values, which are temp paths.
func argvWithoutFiles(argv []string) string {
	var out []string
	for i := 0; i < len(argv); i++ {
		if argv[i] == "-f" || argv[i] == "--project-directory" {
			i++
			continue
		}
		out = append(out, argv[i])
	}
	return strings.Join(out, " ")
}
