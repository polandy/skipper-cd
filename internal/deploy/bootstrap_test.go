package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// bootstrapEnv is a deployer over two stack dirs with a fresh state dir, so the first run is a bootstrap run.
type bootstrapEnv struct {
	d        *Deployer
	runner   *recordingRunner
	stateDir string
	cfg      *config.Config
	emitted  *[]events.DeployEvent
}

func newBootstrapEnv(t *testing.T) *bootstrapEnv {
	t.Helper()
	baseDir := t.TempDir()
	for _, name := range []string{"api", "web"} {
		dir := filepath.Join(baseDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "docker-compose.yml"), composeWithImage("nginx:1.25"))
	}

	runner := &recordingRunner{}
	stateDir := t.TempDir()
	emitted := &[]events.DeployEvent{}
	d := New(Config{
		Runner:       runner,
		Outputter:    runner,
		CommitReader: &fakeCommitReader{},
		RepoDir:      baseDir,
		StateDir:     stateDir,
		EventSink:    func(e events.DeployEvent) { *emitted = append(*emitted, e) },
	})

	return &bootstrapEnv{
		d:        d,
		runner:   runner,
		stateDir: stateDir,
		emitted:  emitted,
		cfg: &config.Config{
			RepoURL:       "ssh://git@example.com/repo.git",
			StacksBaseDir: baseDir,
			Stacks:        []config.Stack{{Name: "api"}, {Name: "web"}},
		},
	}
}

func (e *bootstrapEnv) countCalls(subcommand string) int {
	n := 0
	for _, c := range e.runner.calls {
		if slices.Contains(c.args, subcommand) {
			n++
		}
	}
	return n
}

func (e *bootstrapEnv) statusesFor(stack string) []events.Status {
	var out []events.Status
	for _, ev := range *e.emitted {
		if ev.Stack == stack {
			out = append(out, ev.Status)
		}
	}
	return out
}

// A bootstrap run still deploys every stack, so `up` converges the host.
func TestDeployAllStacks_BootstrapStillDeploysEveryStack(t *testing.T) {
	env := newBootstrapEnv(t)

	env.d.DeployAllStacks(context.Background(), env.cfg)

	if got := env.countCalls("up"); got != 2 {
		t.Errorf("up calls = %d, want 2 — a bootstrap run must still converge every stack", got)
	}
	for _, stack := range []string{"api", "web"} {
		if got := env.statusesFor(stack); !slices.Contains(got, events.StatusSuccess) {
			t.Errorf("%s statuses = %v, want a successful deploy", stack, got)
		}
	}
}

// No pull on a bootstrap run: every image reads as changed, so a pull would move every floating tag unattended.
func TestDeployAllStacks_BootstrapDoesNotPull(t *testing.T) {
	env := newBootstrapEnv(t)

	env.d.DeployAllStacks(context.Background(), env.cfg)

	if got := env.countCalls("pull"); got != 0 {
		t.Errorf("pull calls = %d, want 0 on a bootstrap run", got)
	}
}

// Suppression lasts one run: once state exists, a changed tag pulls.
func TestDeployAllStacks_PullsAgainAfterTheBootstrapRun(t *testing.T) {
	env := newBootstrapEnv(t)
	env.d.DeployAllStacks(context.Background(), env.cfg)
	if got := env.countCalls("pull"); got != 0 {
		t.Fatalf("bootstrap run: pull calls = %d, want 0", got)
	}

	// An unchanged second run pulls nothing either — for the ordinary reason.
	env.d.DeployAllStacks(context.Background(), env.cfg)
	if got := env.countCalls("pull"); got != 0 {
		t.Errorf("unchanged run: pull calls = %d, want 0", got)
	}

	writeFile(t, filepath.Join(env.cfg.StacksBaseDir, "api", "docker-compose.yml"), composeWithImage("nginx:1.26"))
	env.d.DeployAllStacks(context.Background(), env.cfg)
	if got := env.countCalls("pull"); got != 1 {
		t.Errorf("after an image change: pull calls = %d, want 1 — suppression must not outlive the bootstrap run", got)
	}
}

// A bootstrap build drops --pull, which would refresh the Dockerfile base image unasked.
func TestDeployAllStacks_BootstrapBuildsWithoutPull(t *testing.T) {
	baseDir := t.TempDir()
	dir := filepath.Join(baseDir, "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "Dockerfile"), "FROM alpine:3.20\n")
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), "services:\n  app:\n    build: .\n")

	runner := &recordingRunner{}
	d := New(Config{Runner: runner, CommitReader: &fakeCommitReader{}, RepoDir: baseDir, StateDir: t.TempDir()})
	cfg := &config.Config{
		RepoURL:       "ssh://git@example.com/repo.git",
		StacksBaseDir: baseDir,
		Stacks:        []config.Stack{{Name: "app"}},
	}

	d.DeployAllStacks(context.Background(), cfg)

	var buildArgs []string
	for _, c := range runner.calls {
		if slices.Contains(c.args, "build") {
			buildArgs = c.args
		}
	}
	if buildArgs == nil {
		t.Fatal("expected a docker compose build call")
	}
	if slices.Contains(buildArgs, "--pull") {
		t.Errorf("build args = %v, want no --pull on a bootstrap run", buildArgs)
	}
}

// A rebuild that interrupts the first run leaves only the host's hashes; the resumed run is still the first one (ADR-0051).
func TestDeployAllStacks_FirstRunInterruptedByTheRebuildResumesWithoutPulling(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record string // the record the next start finds
		want   []events.Status
		// counted is the attempts saved when the cut-off rebuild is repeated.
		counted int
	}{
		{name: "rebuild ran to its end", record: "success exited 0 id\n", want: []events.Status{events.StatusSuccess}},
		{name: "rebuild was cut off", record: startedRecord + "\n", want: []events.Status{events.StatusFailed, events.StatusSuccess}, counted: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newBootstrapEnv(t)
			nixFile := filepath.Join(env.cfg.StacksBaseDir, "flake.nix")
			writeFile(t, nixFile, "{ }")
			enabled := true
			env.cfg.NixOSRebuild = &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles}
			hashes, err := nixos.HashFiles(env.cfg.StacksBaseDir)
			if err != nil {
				t.Fatal(err)
			}
			interrupted := emptyStateFor(env.cfg.StacksBaseDir)
			interrupted.recordStack(NixosStateKey, hashes)
			interrupted.markNixOSRebuildInFlight([]string{nixFile})
			if err := saveDeployState(env.stateDir, interrupted); err != nil {
				t.Fatal(err)
			}

			writeFile(t, filepath.Join(env.stateDir, rebuildResultName), tc.record)
			attempts := countedAttempts(t, env.runner, env.stateDir)

			env.d.DeployAllStacks(context.Background(), env.cfg)

			if got := env.statusesFor(NixosStateKey); !slices.Equal(got, tc.want) {
				t.Errorf("_nixos statuses = %v, want %v", got, tc.want)
			}
			if *attempts != tc.counted {
				t.Errorf("counted attempts = %d, want %d", *attempts, tc.counted)
			}
			if got := env.countCalls("up"); got != 2 {
				t.Errorf("up calls = %d, want 2", got)
			}
			if got := env.countCalls("pull"); got != 0 {
				t.Errorf("pull calls = %d, want 0 on a resumed first run", got)
			}

			// The run is complete now, so an image change pulls again.
			writeFile(t, filepath.Join(env.cfg.StacksBaseDir, "api", "docker-compose.yml"), composeWithImage("nginx:1.26"))
			env.d.DeployAllStacks(context.Background(), env.cfg)
			if got := env.countCalls("pull"); got != 1 {
				t.Errorf("after an image change: pull calls = %d, want 1", got)
			}
		})
	}
}

// interruption cuts a run short while its last stack's `up` is in flight.
type interruption struct {
	name string
	kill bool // leaves state.yaml as it was at that moment; otherwise the run's context is cancelled
}

var interruptions = []interruption{{name: "stop"}, {name: "kill", kill: true}}

// newResumedFirstRunEnv is a first run a NixOS rebuild interrupted: only _nixos is recorded, and api, signal and web still have to deploy.
func newResumedFirstRunEnv(t *testing.T) *heldEnv {
	t.Helper()
	env := newHeldEnv(t, config.Stack{Name: "api"}, config.Stack{Name: "signal"}, config.Stack{Name: "web"})
	state := newEmptyState()
	state.recordStack(NixosStateKey, stackFileHashes{"flake.nix": "h"})
	if err := saveDeployState(env.stateDir, state); err != nil {
		t.Fatal(err)
	}
	return env
}

// runInterrupted runs until web's `up`, cuts the run there and restarts skipper; fail decides each earlier command.
func (env *heldEnv) runInterrupted(how interruption, fail func(dir string, args []string) error) {
	env.t.Helper()
	statePath := filepath.Join(env.stateDir, stateFileName)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var atKill []byte
	reached := false
	defaultFail := env.runner.failFn
	env.runner.failFn = func(dir string, args []string) error {
		if filepath.Base(dir) != "web" || !isDeployUp(args) {
			return fail(filepath.Base(dir), args)
		}
		reached = true
		if how.kill {
			var err error
			if atKill, err = os.ReadFile(statePath); err != nil {
				env.t.Fatal(err)
			}
			return nil
		}
		cancel()
		return context.Canceled
	}
	env.d.DeployAllStacks(ctx, env.cfg)
	if !reached {
		env.t.Fatal("web's up never ran, so the run was not interrupted")
	}
	if how.kill {
		if err := os.WriteFile(statePath, atKill, 0o600); err != nil {
			env.t.Fatal(err)
		}
	}
	env.runner.failFn = defaultFail
	env.d = env.newDeployer(nil, env.cfg.StacksBaseDir)
}

func failUpOf(stack string) func(string, []string) error {
	return func(dir string, args []string) error {
		if dir == stack && isDeployUp(args) {
			return errors.New("new version failed to start")
		}
		return nil
	}
}

// What a resumed first run learned about its stacks survives its next interruption, and the rest still deploys without a pull.
func TestDeployAllStacks_ResumedFirstRunKeepsAFailedStackHeldAfterAnInterruption(t *testing.T) {
	for _, how := range interruptions {
		t.Run(how.name, func(t *testing.T) {
			env := newResumedFirstRunEnv(t)

			env.runInterrupted(how, failUpOf("signal"))

			state := env.state()
			if h, held := state.heldFor("signal"); !held || h.Status != events.StatusFailed {
				t.Errorf("held signal = %+v, %v, want the failed change held", h, held)
			}
			if got, want := state.possiblyRunningCommits("signal"), []string{"abc123"}; !slices.Equal(got, want) {
				t.Errorf("possibly running of signal = %v, want %v", got, want)
			}
			if got := state.StackCommits["api"]; got != "abc123" {
				t.Errorf("api's commit = %q, want abc123", got)
			}
			if len(state.hashesFor("api")) == 0 {
				t.Error("api's hashes are lost, want them recorded")
			}

			before := len(env.runner.calls)
			statuses, ups := env.run("signal")
			if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
				t.Errorf("resumed: signal statuses %v, %d ups; want exactly [held] and no up", statuses, ups)
			}
			var deployed []string
			for _, c := range env.runner.calls[before:] {
				if isDeployUp(c.args) {
					deployed = append(deployed, filepath.Base(c.dir))
				}
			}
			if want := []string{"web"}; !slices.Equal(deployed, want) {
				t.Errorf("resumed: deployed %v, want %v", deployed, want)
			}
			assertCommandNotCalled(t, env.runner.calls, "pull")
			if got := env.state().LastDeployedCommit; got != "abc123" {
				t.Errorf("last_deployed_commit = %q after the completed run, want abc123", got)
			}
		})
	}
}

func TestDeployAllStacks_ResumedFirstRunKeepsCountingFailuresBeforeStart(t *testing.T) {
	for _, how := range interruptions {
		t.Run(how.name, func(t *testing.T) {
			env := newResumedFirstRunEnv(t)
			env.cfg.Stacks[1].Hooks.PreDeploy = []string{"backup"}
			failHook := func(_ string, args []string) error {
				if slices.Contains(args, "backup") {
					return errors.New("backup failed")
				}
				return nil
			}

			for attempt := 1; attempt <= 2; attempt++ {
				env.runInterrupted(how, failHook)

				if h, _ := env.state().heldFor("signal"); h.Attempts != attempt {
					t.Fatalf("attempts = %d after failure %d, want %d", h.Attempts, attempt, attempt)
				}
				env.advance(preStartBackoffBase)
			}
		})
	}
}

func TestDeployAllStacks_ResumedFirstRunKeepsTheRollbackBaseAfterAnInterruption(t *testing.T) {
	for _, how := range interruptions {
		t.Run(how.name, func(t *testing.T) {
			env := newResumedFirstRunEnv(t)
			env.runInterrupted(how, func(string, []string) error { return nil })
			api := filepath.Join(env.cfg.StacksBaseDir, "api", "docker-compose.yml")
			env.d = env.newDeployer(map[string][]byte{"abc123:" + api: []byte(composeWithImage("api:2"))}, env.cfg.StacksBaseDir)
			env.reader.head = "def456"
			writeFile(t, api, composeWithImage("api:3"))
			env.runner.failFn = func(dir string, args []string) error { return failUpOf("api")(filepath.Base(dir), args) }

			statuses, _ := env.run("api")

			if want := []events.Status{events.StatusDeploying, events.StatusRolledBack}; !slices.Equal(statuses, want) {
				t.Errorf("api statuses = %v, want %v", statuses, want)
			}
			// api is recorded, so its changed image pulls; web was never recorded and does not.
			if a, w := env.pulls("api"), env.pulls("web"); a != 1 || w != 0 {
				t.Errorf("pulls: api %d, web %d; want 1 and 0", a, w)
			}
		})
	}
}

// Only the first run holds pulls back: a stack added after it is refreshed like any other.
func TestDeployAllStacks_AStackAddedAfterTheFirstRunPulls(t *testing.T) {
	env := newResumedFirstRunEnv(t)
	all := env.cfg.Stacks
	env.cfg.Stacks = all[:2]
	env.run("api")
	assertCommandNotCalled(t, env.runner.calls, "pull")

	env.cfg.Stacks = all
	env.run("web")

	if got := env.pulls("web"); got != 1 {
		t.Errorf("pulls of the added stack = %d, want 1", got)
	}
}
