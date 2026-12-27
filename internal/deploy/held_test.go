package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// heldEnv is stack "signal" (optionally a dependent "app") whose new version can fail after it started.
type heldEnv struct {
	t           *testing.T
	d           *Deployer
	cfg         *config.Config
	runner      *recordingRunner
	reader      *fakeCommitReader
	stateDir    string
	composePath string
	emitted     []events.DeployEvent
	// failStart fails the deploy's own `up`; the rollback's still succeeds.
	failStart bool
	// failPull fails `pull`, a failure before any container is touched.
	failPull bool
	// clock is what the deployer reads as now; advance moves it.
	clock time.Time
	// heldAtEmit records per signal status whether HeldStacks() listed the stack at emit time.
	heldAtEmit map[events.Status]bool
}

func newHeldEnv(t *testing.T, stacks ...config.Stack) *heldEnv {
	t.Helper()
	if len(stacks) == 0 {
		stacks = []config.Stack{{Name: "signal"}}
	}
	baseDir := t.TempDir()
	env := &heldEnv{t: t, stateDir: t.TempDir(), clock: time.Date(2026, 10, 7, 2, 6, 0, 0, time.UTC)}
	seed := newEmptyState()
	seed.LastDeployedCommit = "old-sha"
	files := map[string][]byte{}
	for _, s := range stacks {
		dir := filepath.Join(baseDir, s.Name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "docker-compose.yml")
		writeFile(t, path, composeWithImage(s.Name+":2"))
		seed.Stacks[s.Name] = stackFileHashes{path: "hash-of-v1"}
		files["old-sha:"+path] = []byte(composeWithImage(s.Name + ":1"))
		if s.Name == "signal" {
			env.composePath = path
		}
	}
	if err := saveDeployState(env.stateDir, seed); err != nil {
		t.Fatal(err)
	}
	env.runner = &recordingRunner{failFn: func(_ string, args []string) error {
		if env.failStart && isDeployUp(args) {
			return errors.New("new version failed to start")
		}
		if env.failPull && slices.Contains(args, "pull") {
			return errors.New("registry unreachable")
		}
		return nil
	}}
	env.d = env.newDeployer(files, baseDir)
	env.cfg = &config.Config{StacksBaseDir: baseDir, Stacks: stacks}
	return env
}

// newDeployer builds a deployer over the env's state, runner and clock; calling it again stands in for a restart.
func (env *heldEnv) newDeployer(files map[string][]byte, repoDir string) *Deployer {
	env.reader = &fakeCommitReader{files: files}
	return New(Config{
		Runner:       env.runner,
		Outputter:    env.runner,
		CommitReader: env.reader,
		RepoDir:      repoDir,
		StateDir:     env.stateDir,
		EventSink: func(e events.DeployEvent) {
			env.emitted = append(env.emitted, e)
			if e.Stack == "signal" {
				if env.heldAtEmit == nil {
					env.heldAtEmit = map[events.Status]bool{}
				}
				_, held := env.d.HeldStacks()["signal"]
				env.heldAtEmit[e.Status] = held
			}
		},
		Now: func() time.Time { return env.clock },
	})
}

// advance moves the deployer's clock forward.
func (env *heldEnv) advance(d time.Duration) { env.clock = env.clock.Add(d) }

// pulls counts a stack's `pull` calls: the attempt signal for a failure before start.
func (env *heldEnv) pulls(stack string) int {
	n := 0
	for _, c := range env.runner.calls {
		if slices.Contains(c.args, "pull") && filepath.Base(c.dir) == stack {
			n++
		}
	}
	return n
}

// run performs one full run and returns the stack's statuses in order and its deploy `up` count.
func (env *heldEnv) run(stack string) (statuses []events.Status, deployUps int) {
	env.t.Helper()
	env.emitted = nil
	before := len(env.runner.calls)
	env.d.DeployAllStacks(context.Background(), env.cfg)
	for _, e := range env.emitted {
		if e.Stack == stack {
			statuses = append(statuses, e.Status)
		}
	}
	for _, c := range env.runner.calls[before:] {
		if isDeployUp(c.args) && filepath.Base(c.dir) == stack {
			deployUps++
		}
	}
	return statuses, deployUps
}

func (env *heldEnv) state() *persistedState {
	env.t.Helper()
	s, err := loadPersistedDeployState(env.stateDir, "")
	if err != nil {
		env.t.Fatal(err)
	}
	return s
}

func TestDeployAllStacks_HoldsChangeThatRolledBack(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true

	statuses, ups := env.run("signal")
	if !slices.Contains(statuses, events.StatusRolledBack) || ups != 1 {
		t.Fatalf("run 1: statuses %v, deploy ups %d; want a rolled_back after one up", statuses, ups)
	}

	statuses, ups = env.run("signal")
	if ups != 0 {
		t.Errorf("run 2: %d deploy ups, want none while the change is held", ups)
	}
	if !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Errorf("run 2: statuses %v, want exactly [held]", statuses)
	}

	held := env.d.HeldStacks()
	h, ok := held["signal"]
	if !ok {
		t.Fatalf("HeldStacks() = %v, want signal held", held)
	}
	if h.Status != events.StatusRolledBack || h.Since.IsZero() {
		t.Errorf("held view = %+v, want status rolled_back and a since time", h)
	}
}

// A reader reacting to the failure event (the UI's retry) must already see the hold, or the retry is rejected.
func TestDeployAllStacks_PublishesHoldBeforeTheFailureEvent(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failStart bool
		failPull  bool
		status    events.Status
	}{
		{"failed after start", true, false, events.StatusRolledBack},
		{"failed before start", false, true, events.StatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t)
			env.failStart, env.failPull = tc.failStart, tc.failPull
			env.run("signal")
			held, emitted := env.heldAtEmit[tc.status]
			if !emitted {
				t.Fatalf("no %s event emitted; emitted %v", tc.status, env.heldAtEmit)
			}
			if !held {
				t.Errorf("HeldStacks() did not list signal when its %s event was emitted", tc.status)
			}
		})
	}
}

// A new commit that changes the stack's inputs releases the hold.
func TestDeployAllStacks_NewCommitReleasesHold(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true
	env.run("signal")

	env.failStart = false
	writeFile(t, env.composePath, composeWithImage("signal:3"))
	statuses, ups := env.run("signal")
	if ups != 1 || !slices.Contains(statuses, events.StatusSuccess) {
		t.Fatalf("statuses %v, deploy ups %d; want the new commit deployed", statuses, ups)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("a successful deploy must clear the hold")
	}
	if _, ok := env.d.HeldStacks()["signal"]; ok {
		t.Error("HeldStacks() must no longer list the stack")
	}
}

// One retry is one attempt: failing again holds the change again.
func TestDeployAllStacks_RetryRequestDeploysHeldChangeOnce(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true
	env.run("signal")

	if env.d.RequestRetry("signal") != nil {
		t.Fatal("RequestRetry must accept a held stack")
	}
	statuses, ups := env.run("signal")
	if ups != 1 || !slices.Contains(statuses, events.StatusRolledBack) {
		t.Fatalf("retry run: statuses %v, deploy ups %d; want one more attempt", statuses, ups)
	}

	statuses, ups = env.run("signal")
	if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Errorf("after the retry: statuses %v, deploy ups %d; want held again", statuses, ups)
	}
}

// Only a held stack accepts a retry; anything else has nothing to retry.
func TestRequestRetry_RejectsStackThatIsNotHeld(t *testing.T) {
	env := newHeldEnv(t)
	env.run("signal") // deploys fine

	if err := env.d.RequestRetry("signal"); !errors.Is(err, ErrNothingHeld) {
		t.Errorf("RequestRetry of a stack that is not held = %v, want ErrNothingHeld", err)
	}
	if err := env.d.RequestRetry("unknown"); !errors.Is(err, ErrNothingHeld) {
		t.Errorf("RequestRetry of an unknown stack = %v, want ErrNothingHeld", err)
	}
}

// A paused stack would only queue the retry, so it is refused with the reason, and works again after the pause.
func TestRequestRetry_RefusesPausedStack(t *testing.T) {
	off := false
	for _, tt := range []struct {
		name  string
		pause func(c *autosync.Controller, v *bool)
	}{
		{"stack paused", func(c *autosync.Controller, v *bool) { c.SetStack("signal", v) }},
		{"everything paused", func(c *autosync.Controller, v *bool) { c.SetGlobal(v) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newHeldEnv(t)
			ctrl := autosync.NewController(nil, nil)
			env.d.autosync = ctrl
			env.failStart = true
			env.run("signal")

			tt.pause(ctrl, &off)
			err := env.d.RequestRetry("signal")
			if err == nil || err.Error() != "stack signal: autosync is paused; resume it, then retry" {
				t.Errorf("RequestRetry while paused = %v, want a refusal that names the pause", err)
			}

			tt.pause(ctrl, nil)
			statuses, ups := env.run("signal")
			if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
				t.Errorf("after the pause: statuses %v, deploy ups %d; want still held", statuses, ups)
			}
			if err := env.d.RequestRetry("signal"); err != nil {
				t.Errorf("RequestRetry after the pause = %v, want accepted", err)
			}
		})
	}
}

// A request accepted just before the pause must not redeploy the bad version when autosync resumes.
func TestDeployAllStacks_PausedRunDropsRetryRequest(t *testing.T) {
	off := false
	env := newHeldEnv(t)
	ctrl := autosync.NewController(nil, nil)
	env.d.autosync = ctrl
	env.failStart = true
	env.run("signal")
	if err := env.d.RequestRetry("signal"); err != nil {
		t.Fatal(err)
	}

	ctrl.SetStack("signal", &off)
	statuses, ups := env.run("signal")
	if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusQueued}) {
		t.Fatalf("paused run: statuses %v, deploy ups %d; want queued", statuses, ups)
	}

	ctrl.SetStack("signal", nil)
	statuses, ups = env.run("signal")
	if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Errorf("after resuming: statuses %v, deploy ups %d; want held", statuses, ups)
	}
}

// A run that blocks the held stack behind its dependency uses the request up, like a paused one.
func TestDeployAllStacks_BlockedRunDropsRetryRequest(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal"}, config.Stack{Name: "app", DependsOn: []string{"signal"}})
	failing := "app"
	env.runner.failFn = func(dir string, args []string) error {
		if isDeployUp(args) && filepath.Base(dir) == failing {
			return errors.New("new version failed to start")
		}
		return nil
	}
	env.run("app")

	failing = "signal"
	writeFile(t, env.composePath, composeWithImage("signal:3"))
	env.run("signal")
	if err := env.d.RequestRetry("app"); err != nil {
		t.Fatal(err)
	}
	statuses, ups := env.run("app")
	if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusBlocked}) {
		t.Fatalf("blocked run: statuses %v, deploy ups %d; want blocked", statuses, ups)
	}

	failing = ""
	writeFile(t, env.composePath, composeWithImage("signal:4"))
	statuses, ups = env.run("app")
	if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Errorf("after the dependency recovered: statuses %v, deploy ups %d; want held", statuses, ups)
	}
}

// A retry that succeeds clears the hold.
func TestDeployAllStacks_SuccessfulRetryClearsHold(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true
	env.run("signal")

	env.failStart = false
	if err := env.d.RequestRetry("signal"); err != nil {
		t.Fatal(err)
	}
	statuses, _ := env.run("signal")
	if !slices.Contains(statuses, events.StatusSuccess) {
		t.Fatalf("statuses %v, want the retry to succeed", statuses)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("a successful retry must clear the hold")
	}
}

// A failure before start is retried after its backoff (ADR-0064); a successful retry leaves nothing held.
func TestDeployAllStacks_TransientFailureBeforeStartHealsOnRetry(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true
	statuses, _ := env.run("signal")
	if !slices.Contains(statuses, events.StatusFailed) {
		t.Fatalf("run 1: statuses %v, want failed", statuses)
	}

	env.failPull = false
	env.advance(preStartBackoffBase)
	statuses, ups := env.run("signal")
	if ups != 1 || !slices.Contains(statuses, events.StatusSuccess) {
		t.Errorf("run 2: statuses %v, deploy ups %d; want the change retried", statuses, ups)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("a successful retry must leave nothing held")
	}
	if _, ok := env.d.HeldStacks()["signal"]; ok {
		t.Error("HeldStacks() must not list a stack that deployed")
	}
}

// Each attempt waits twice as long as the last, and the third failure holds the change.
func TestDeployAllStacks_BacksOffThenHoldsFailureBeforeStart(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true

	// tick advances the clock and runs once, returning the statuses and pull attempts.
	tick := func(by time.Duration) ([]events.Status, int) {
		env.advance(by)
		before := env.pulls("signal")
		statuses, ups := env.run("signal")
		if ups != 0 {
			t.Fatalf("a failure before start must never reach up, got %d", ups)
		}
		return statuses, env.pulls("signal") - before
	}
	attempted := func(step string, statuses []events.Status, pulls int) {
		t.Helper()
		if pulls != 1 || !slices.Contains(statuses, events.StatusFailed) {
			t.Fatalf("%s: statuses %v, %d pulls; want one failed attempt", step, statuses, pulls)
		}
	}
	waited := func(step string, statuses []events.Status, pulls int) {
		t.Helper()
		if pulls != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
			t.Fatalf("%s: statuses %v, %d pulls; want exactly [held] and no attempt", step, statuses, pulls)
		}
	}

	s, p := tick(0)
	attempted("first attempt", s, p)
	s, p = tick(time.Minute)
	waited("1 min after the first failure", s, p)
	s, p = tick(preStartBackoffBase - time.Minute)
	attempted("5 min after the first failure", s, p)
	s, p = tick(preStartBackoffBase)
	waited("5 min after the second failure", s, p)
	s, p = tick(preStartBackoffBase)
	attempted("10 min after the second failure", s, p)

	h, ok := env.d.HeldStacks()["signal"]
	if !ok || !h.RetryAt.IsZero() || h.Attempts != preStartHoldAfter || h.Status != events.StatusFailed {
		t.Fatalf("after the third failure HeldStacks()[signal] = %+v (ok=%v); want held for good after %d attempts", h, ok, preStartHoldAfter)
	}
	s, p = tick(24 * time.Hour)
	waited("a day after the hold", s, p)
}

// The alerting gauge is raised only once a backoff turns into a final hold.
// Own stack name: the gauge is process-global and other tests hold signal.
func TestDeployAllStacks_HeldGaugeOnlyForAHoldThatNeedsAnOperator(t *testing.T) {
	const stack = "gauge-backoff"
	metrics.StackHeld.DeleteLabelValues(stack) // process-global: a repeat run starts clean
	env := newHeldEnv(t, config.Stack{Name: stack})
	env.failPull = true
	env.run(stack)
	if _, ok := env.d.HeldStacks()[stack]; !ok {
		t.Fatal("the failed attempt must be recorded as a backoff")
	}
	if heldGauge(t, stack) != 0 {
		t.Error("skipper_stack_held must not be raised while the change still retries on its own")
	}
	for range preStartHoldAfter - 1 {
		env.advance(time.Hour)
		env.run(stack)
	}
	if heldGauge(t, stack) != 1 {
		t.Error("skipper_stack_held must be raised once the change is held")
	}
}

// heldGauge reads skipper_stack_held for a stack; a deleted series reads 0.
func heldGauge(t *testing.T, stack string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.StackHeld.WithLabelValues(stack).Write(&m); err != nil {
		t.Fatalf("read gauge: %v", err)
	}
	return m.GetGauge().GetValue()
}

// A new push resets the count: the new inputs get their own attempts.
func TestDeployAllStacks_NewCommitReleasesBackoff(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true
	env.run("signal")

	env.failPull = false
	writeFile(t, env.composePath, composeWithImage("signal:3"))
	env.advance(time.Minute)
	statuses, ups := env.run("signal")
	if ups != 1 || !slices.Contains(statuses, events.StatusSuccess) {
		t.Fatalf("statuses %v, deploy ups %d; want the new commit deployed despite the backoff", statuses, ups)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("a successful deploy must clear the backoff")
	}
}

// The retry button attempts a backing-off change now, and is one attempt.
func TestDeployAllStacks_RetryRequestSkipsTheBackoff(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true
	env.run("signal")

	if env.d.RequestRetry("signal") != nil {
		t.Fatal("RequestRetry must accept a stack that is backing off")
	}
	env.advance(time.Minute)
	before := env.pulls("signal")
	statuses, _ := env.run("signal")
	if env.pulls("signal") != before+1 || !slices.Contains(statuses, events.StatusFailed) {
		t.Fatalf("retry run: statuses %v; want one more attempt inside the backoff", statuses)
	}
	if h := env.state().Held["signal"]; h.Attempts != 2 {
		t.Errorf("attempts = %d after the retry failed, want 2", h.Attempts)
	}

	env.advance(time.Minute)
	statuses, _ = env.run("signal")
	if !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Errorf("after the retry: statuses %v, want held again", statuses)
	}
}

func TestDeployAllStacks_RetryOfHoldAfterFailuresBeforeStart(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true
	for range preStartHoldAfter {
		env.run("signal")
		env.advance(time.Hour)
	}

	if err := env.d.RequestRetry("signal"); err != nil {
		t.Fatal(err)
	}
	before := env.pulls("signal")
	env.run("signal")
	if env.pulls("signal") != before+1 {
		t.Fatal("the retry must attempt the held change once more")
	}
	if h, ok := env.d.HeldStacks()["signal"]; !ok || !h.RetryAt.IsZero() {
		t.Errorf("after a failed retry HeldStacks()[signal] = %+v (ok=%v); want held again, no backoff", h, ok)
	}

	env.failPull = false
	if err := env.d.RequestRetry("signal"); err != nil {
		t.Fatal(err)
	}
	statuses, _ := env.run("signal")
	if !slices.Contains(statuses, events.StatusSuccess) {
		t.Fatalf("statuses %v, want the second retry to deploy", statuses)
	}
	if _, ok := env.d.HeldStacks()["signal"]; ok {
		t.Error("a successful retry must release the hold")
	}
}

// A revert to the deployed inputs ends the backoff: nothing is pending.
func TestDeployAllStacks_RevertReleasesBackoff(t *testing.T) {
	env := newHeldEnv(t)
	env.run("signal") // deploys signal:2, recording its inputs

	writeFile(t, env.composePath, composeWithImage("signal:3"))
	env.failPull = true
	env.run("signal")
	if _, ok := env.state().Held["signal"]; !ok {
		t.Fatal("the failed push must be backing off")
	}

	writeFile(t, env.composePath, composeWithImage("signal:2"))
	statuses, _ := env.run("signal")
	if !slices.Equal(statuses, []events.Status{events.StatusSkipped}) {
		t.Fatalf("statuses %v, want the reverted stack skipped as unchanged", statuses)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("a revert must release the backoff")
	}
}

// Attempts and the next attempt live in state.yaml, so a restart neither retries early nor resets the count.
func TestDeployAllStacks_BackoffSurvivesRestart(t *testing.T) {
	env := newHeldEnv(t)
	env.failPull = true
	env.run("signal")

	env.d = env.newDeployer(nil, filepath.Dir(filepath.Dir(env.composePath)))
	if h, ok := env.d.HeldStacks()["signal"]; !ok || h.RetryAt.IsZero() {
		t.Fatalf("restarted HeldStacks()[signal] = %+v (ok=%v), want the backoff seeded from state", h, ok)
	}
	env.advance(time.Minute)
	before := env.pulls("signal")
	statuses, _ := env.run("signal")
	if env.pulls("signal") != before || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Fatalf("restarted run inside the backoff: statuses %v; want [held] and no attempt", statuses)
	}
	env.advance(preStartBackoffBase)
	env.run("signal")
	if h := env.state().Held["signal"]; h.Attempts != 2 {
		t.Errorf("attempts = %d after the first attempt following the restart, want 2", h.Attempts)
	}
}

// A build cut short by shutdown is not counted as an attempt.
func TestDeployAllStacks_ShutdownDuringDeployIsNotAnAttempt(t *testing.T) {
	env := newHeldEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "pull") {
			cancel()
			return context.Canceled
		}
		return nil
	}
	env.d.DeployAllStacks(ctx, env.cfg)
	if h, ok := env.state().Held["signal"]; ok {
		t.Errorf("a deploy cut short by shutdown must not be counted, got %+v", h)
	}
}

// An up cut short by shutdown (tagged ErrNewVersionFailed) must not store a hold: the change rolls out after restart.
func TestDeployAllStacks_ShutdownDuringUpStoresNoHold(t *testing.T) {
	env := newHeldEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	var ups int
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			ups++
			cancel()
			return context.Canceled
		}
		return nil
	}
	env.d.DeployAllStacks(ctx, env.cfg)
	if ups == 0 {
		t.Fatal("up never ran, so the shutdown path was not reached")
	}
	if h, ok := env.state().Held["signal"]; ok {
		t.Errorf("a shutdown during up must not store a hold, got %+v", h)
	}
}

// With rollback off the event is a plain failed, but the change is held all the same.
func TestDeployAllStacks_HoldsFailedStartWithRollbackDisabled(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(config.RollbackNever)})
	env.failStart = true
	statuses, _ := env.run("signal")
	if !slices.Contains(statuses, events.StatusFailed) {
		t.Fatalf("run 1: statuses %v, want failed", statuses)
	}

	statuses, ups := env.run("signal")
	if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
		t.Errorf("run 2: statuses %v, deploy ups %d; want held", statuses, ups)
	}
}

// A held stack's changed dependents stay blocked: its change never deployed.
func TestDeployAllStacks_HeldStackBlocksChangedDependents(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal"}, config.Stack{Name: "app", DependsOn: []string{"signal"}})
	env.failStart = true
	env.run("signal")

	env.failStart = false
	statuses, ups := env.run("app")
	if ups != 0 || !slices.Contains(statuses, events.StatusBlocked) {
		t.Errorf("app: statuses %v, deploy ups %d; want blocked behind the held dependency", statuses, ups)
	}
}

func TestNew_SeedsHeldViewFromState(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true
	env.run("signal")

	fresh := New(Config{Runner: env.runner, StateDir: env.stateDir})
	if _, ok := fresh.HeldStacks()["signal"]; !ok {
		t.Error("a restarted deployer must report the held stack before its first run")
	}
}

// Unrestored outlives the hold: it says what runs, not what is waiting.
func TestDeployAllStacks_RecordsStackLeftOnAFailedVersion(t *testing.T) {
	never, patchOnly := rollbackPolicy(config.RollbackNever), rollbackPolicy(config.RollbackPatchOnly)
	for _, tc := range []struct {
		name     string
		rollback *config.RollbackPolicy
		then     func(t *testing.T, env *heldEnv)
		want     bool
	}{
		{"rollback off", never, nil, true},
		{"beyond patch_only", patchOnly, nil, true},
		{"rolled back", nil, nil, false},
		{"next push fails before start", never, func(t *testing.T, env *heldEnv) {
			env.failStart, env.failPull = false, true
			writeFile(t, env.composePath, composeWithImage("signal:3"))
			env.run("signal")
			if h := env.state().Held["signal"]; h.Attempts != 1 {
				t.Fatalf("setup: held = %+v, want a first failure before start", h)
			}
		}, true},
		{"next push succeeds", never, func(t *testing.T, env *heldEnv) {
			env.failStart = false
			writeFile(t, env.composePath, composeWithImage("signal:3"))
			env.run("signal")
			if _, held := env.state().Held["signal"]; held {
				t.Fatal("setup: the fix must have deployed")
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: tc.rollback})
			env.failStart = true
			env.run("signal")
			if _, held := env.state().Held["signal"]; !held {
				t.Fatal("setup: the failed change must be held")
			}
			if tc.then != nil {
				tc.then(t, env)
			}
			if got := env.state().Unrestored["signal"]; got != tc.want {
				t.Errorf("unrestored = %t, want %t", got, tc.want)
			}
		})
	}
}

// A revert converges the containers, so the stack runs its recorded version again.
func TestDeployAllStacks_RevertClearsUnrestored(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(config.RollbackNever)})
	holdThenRevert(t, env)
	if !env.state().Unrestored["signal"] {
		t.Fatal("setup: the failed signal:3 must be recorded as left running")
	}
	env.run("signal")
	if env.state().Unrestored["signal"] {
		t.Error("unrestored must end once the revert converged")
	}
}

// Once the policy allows the restore again, a rolled-back change ends the mark an earlier one left.
func TestDeployAllStacks_AttemptedRestoreClearsUnrestored(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(config.RollbackNever)})
	env.failStart = true
	env.run("signal")
	if !env.state().Unrestored["signal"] {
		t.Fatal("setup: the failed signal:2 must be recorded as left running")
	}

	env.cfg.Stacks[0].Rollback = nil
	writeFile(t, env.composePath, composeWithImage("signal:3"))
	statuses, _ := env.run("signal")
	if !slices.Contains(statuses, events.StatusRolledBack) {
		t.Fatalf("setup: statuses %v, want rolled_back", statuses)
	}
	if env.state().Unrestored["signal"] {
		t.Error("unrestored must end once a restore ran")
	}
}

// Shutdown stores no hold, but the containers may already run the new version.
func TestDeployAllStacks_ShutdownDuringUpRecordsUnrestored(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(config.RollbackNever)})
	ctx, cancel := context.WithCancel(context.Background())
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			cancel()
			return context.Canceled
		}
		return nil
	}
	env.d.DeployAllStacks(ctx, env.cfg)

	state := env.state()
	if _, held := state.Held["signal"]; held || ctx.Err() == nil {
		t.Fatalf("setup: want a shutdown during up without a hold, held = %t, ctx err = %v", held, ctx.Err())
	}
	if !state.Unrestored["signal"] {
		t.Error("unrestored = false, want true: the restore was skipped")
	}
}

// With rollback disabled push A's canary outlives push B's, so push B is not rolled back and the mark stays.
func TestDeployStack_RemovedCanaryKeepsUnrestored(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose)
	run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	state := newEmptyState()
	state.Stacks["app"] = stackFileHashes{"old": "oldhash"}
	baseDir := filepath.Dir(filepath.Dir(run.composePath))
	push := func(image string, before, after []containerLine) error {
		writeFile(t, run.composePath, strings.Replace(rolloutCompose, "nginx:1.25", image, 1))
		canaryUp := false
		runner.failFn = func(_ string, args []string) error {
			canaryUp = canaryUp || slices.Contains(args, "--scale")
			return nil
		}
		runner.outputFn = func(_ int, args []string) ([]byte, error) {
			switch {
			case !slices.Contains(args, "web"):
				return psArray(cl("db1", "db", "")), nil
			case canaryUp:
				return psArray(after...), nil
			default:
				return psArray(before...), nil
			}
		}
		return d.deployStackIfChanged(context.Background(), run.stack, baseDir, "", nil, state)
	}
	old, canaryA := cl("old1", "web", "healthy"), cl("newA", "web", "starting")

	if err := push("nginx:1.26", []containerLine{old}, []containerLine{old, canaryA}); !errors.Is(err, errStillStarting) {
		t.Fatalf("setup: push A err = %v, want still starting", err)
	}
	if !state.Unrestored["app"] {
		t.Fatal("setup: push A's canary must be recorded as left running")
	}

	err := push("nginx:1.27", []containerLine{old, canaryA}, []containerLine{old, canaryA, cl("newB", "web", "unhealthy")})
	if !errors.Is(err, errCanaryUnhealthy) || !errors.Is(err, errRestoreSkipped) || errors.Is(err, ErrRolledBack) {
		t.Fatalf("push B err = %v, want its canary removed and the restore skipped", err)
	}
	if !dockerArgvMentions(runner.calls, "newB") || dockerArgvMentions(runner.calls, "newA") {
		t.Fatalf("setup: only push B's canary may be removed; docker calls=%v", dockerArgv(runner.calls))
	}
	if !state.Unrestored["app"] {
		t.Error("unrestored was cleared although nothing was restored")
	}
}

// A version still starting at the deadline is never rolled back, so it is left running whatever the policy.
func TestDeployStack_StillStartingIsRecordedAsUnrestored(t *testing.T) {
	env := newReadinessEnv(t)
	env.health(func(int) containerLine { return appContainer("running", "starting", 0) })

	if err := env.deploy(t, config.Stack{Name: "mystack"}); !errors.Is(err, errStillStarting) {
		t.Fatalf("setup: err = %v, want still starting", err)
	}
	if !env.state.Unrestored["mystack"] {
		t.Error("unrestored = false, want true: the new version keeps running")
	}
}

// A retry belongs to the run it triggered: one that never reaches the stack uses it up (ADR-0062).
func TestSyncAndDeployAll_RunThatNeverReachesTheStackDropsTheRetry(t *testing.T) {
	for _, tc := range []struct {
		name string
		// breakRun makes the next run end early and returns the repair.
		breakRun func(env *heldEnv) (repair func())
	}{
		{"git sync fails", func(env *heldEnv) func() {
			env.d.syncer = &fakeRepoSyncer{err: errors.New("remote unreachable")}
			env.d.syncRetryDelay = time.Nanosecond
			return func() { env.d.syncer = nil }
		}},
		{"vars_file cannot be read", func(env *heldEnv) func() {
			env.cfg.VarsFile = filepath.Join(env.t.TempDir(), "missing.env")
			return func() { env.cfg.VarsFile = "" }
		}},
		{"nixos phase aborts", func(env *heldEnv) func() {
			env.cfg.NixOSRebuild = derivationCfg().NixOSRebuild
			healthy := env.runner.failFn
			env.runner.failFn = func(name string, args []string) error {
				if name == "nix" {
					return errors.New("evaluation failed")
				}
				return healthy(name, args)
			}
			return func() { env.cfg.NixOSRebuild, env.runner.failFn = nil, healthy }
		}},
		{"stack inputs cannot be hashed", func(env *heldEnv) func() {
			env.cfg.Stacks[0].WatchDirs = []string{filepath.Join(env.t.TempDir(), "missing")}
			return func() { env.cfg.Stacks[0].WatchDirs = nil }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t)
			env.failStart = true
			env.run("signal")
			if err := env.d.RequestRetry("signal"); err != nil {
				t.Fatal(err)
			}

			repair := tc.breakRun(env)
			before := len(env.runner.calls)
			env.d.SyncAndDeployAll(context.Background(), env.cfg)
			for _, c := range env.runner.calls[before:] {
				if isDeployUp(c.args) {
					t.Fatalf("broken run deployed: %v", c.args)
				}
			}
			repair()

			statuses, ups := env.run("signal")
			if ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusHeld}) {
				t.Errorf("after the broken run: statuses %v, deploy ups %d; want held", statuses, ups)
			}
		})
	}
}

// A retry accepted while a run that ends early is going belongs to the follow-up run.
func TestSyncAndDeployAll_RetryAcceptedDuringAnAbortedRunIsKept(t *testing.T) {
	env := newHeldEnv(t)
	env.failStart = true
	env.run("signal")

	var accepted error
	env.d.syncer = &fakeRepoSyncer{
		err:    errors.New("remote unreachable"),
		onSync: func() { accepted = env.d.RequestRetry("signal") },
	}
	env.d.syncRetryDelay = time.Nanosecond
	env.d.SyncAndDeployAll(context.Background(), env.cfg)
	if accepted != nil {
		t.Fatal(accepted)
	}
	env.d.syncer = nil

	if statuses, ups := env.run("signal"); ups != 1 {
		t.Errorf("follow-up run: statuses %v, deploy ups %d; want the retry", statuses, ups)
	}
}
