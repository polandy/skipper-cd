package deploy

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const (
	baselinePS = `[{"ID":"id-web-2","Name":"s-web-2","Service":"web","State":"running","Image":"nginx:2"},
{"ID":"id-web-1","Name":"s-web-1","Service":"web","State":"exited","Image":"nginx:1"},
{"ID":"id-job","Name":"s-job-1","Service":"job","State":"exited","Image":"busybox:1"}]`
	baselineInspect = "id-web-1\t/srv\tweb\t/s-web-1\texited\t\t0\tsha256:aaaaaaaaaaaaffff\th1\talways\t1024\t2000\tdb,web,\n" +
		"id-web-2\t/srv\tweb\t/s-web-2\trunning\t\t0\tsha256:bbbbbbbbbbbbffff\th2\tno\t0\t0\t\n" +
		"id-job\t/srv\tjob\t/s-job-1\texited\t\t0\tsha256:ccccccccccccffff\th3\tno\t0\t0\tweb,\n"
)

// wantBaseline is what baselinePS and baselineInspect describe.
var wantBaseline = map[string]ServiceBaseline{
	"web": {Image: "nginx:1", ImageID: "aaaaaaaaaaaa", ConfigHash: "h1", Containers: 2, RestartPolicy: "always", Memory: 1024, NanoCPUs: 2000, Networks: []string{"db", "web"}},
	"job": {Image: "busybox:1", ImageID: "cccccccccccc", ConfigHash: "h3", Containers: 1, Exited: true, RestartPolicy: "no", Networks: []string{"web"}},
}

// isBaselinePS tells the baseline's `ps --format json --all` from the other reads.
func isBaselinePS(args []string) bool {
	return slices.Contains(args, "ps") && slices.Contains(args, "--format") && slices.Contains(args, "--all")
}

// serveBaseline answers the baseline's two reads and leaves every other read to next.
func serveBaseline(next func(int, []string) ([]byte, error)) func(int, []string) ([]byte, error) {
	return func(call int, args []string) ([]byte, error) {
		switch {
		case isBaselinePS(args):
			return []byte(baselinePS), nil
		case len(args) > 0 && args[0] == "inspect":
			return []byte(baselineInspect), nil
		case next != nil:
			return next(call, args)
		}
		return nil, nil
	}
}

// withoutLine drops the line starting with id.
func withoutLine(lines, id string) string {
	return strings.Join(slices.DeleteFunc(strings.SplitAfter(lines, "\n"), func(l string) bool { return strings.HasPrefix(l, id+"\t") }), "")
}

// oldBaseline is a previous record a test seeds to see whether it survives.
func oldBaseline() map[string]ServiceBaseline {
	return map[string]ServiceBaseline{"app": {Image: "old:1", Containers: 1}}
}

// seedBaseline records oldBaseline for stack in the deployer's state file.
func seedBaseline(t *testing.T, d *Deployer, stack string) {
	t.Helper()
	state := loadTestState(t, d)
	state.recordBaseline(stack, oldBaseline(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err := saveDeployState(d.stateDir, state); err != nil {
		t.Fatal(err)
	}
}

func loadTestState(t *testing.T, d *Deployer) *persistedState {
	t.Helper()
	state, err := loadPersistedDeployState(d.stateDir, d.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func assertBaseline(t *testing.T, state *persistedState, stack string, want map[string]ServiceBaseline) {
	t.Helper()
	if got := state.Baselines[stack].Services; !reflect.DeepEqual(got, want) {
		t.Errorf("baseline of %s = %+v, want %+v", stack, got, want)
	}
}

// argvLog records every docker call, reads and commands alike, in order.
func argvLog(r *recordingRunner) *[][]string {
	log := &[][]string{}
	read := r.outputFn
	r.failFn = func(_ string, args []string) error {
		*log = append(*log, args)
		return nil
	}
	r.outputFn = func(call int, args []string) ([]byte, error) {
		*log = append(*log, args)
		if read != nil {
			return read(call, args)
		}
		return nil, nil
	}
	return log
}

// assertBaselineReads checks that the two argv are the baseline's ps and inspect.
func assertBaselineReads(t *testing.T, got [][]string) {
	t.Helper()
	if len(got) != 2 {
		t.Fatalf("baseline reads = %v, want ps and inspect", got)
	}
	if want := []string{"compose", "ps", "--format", "json", "--all"}; !slices.Equal(got[0], want) {
		t.Errorf("first read = %v, want %v", got[0], want)
	}
	inspect := got[1]
	if len(inspect) != 6 || inspect[0] != "inspect" || inspect[1] != "--format" || !slices.Equal(inspect[3:], []string{"id-web-2", "id-web-1", "id-job"}) {
		t.Errorf("second read = %v, want an inspect of the three containers", inspect)
	}
}

func TestReadBaseline_GroupsByService(t *testing.T) {
	r := &recordingRunner{outputFn: serveBaseline(nil)}
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir()})

	got := d.readBaseline(context.Background(), newStackRun(config.Stack{Name: "web"}, t.TempDir(), nil))

	if !reflect.DeepEqual(got, wantBaseline) {
		t.Errorf("readBaseline() = %+v, want %+v", got, wantBaseline)
	}
	var argv [][]string
	for _, c := range r.outputCalls {
		argv = append(argv, c.args)
	}
	assertBaselineReads(t, argv)
}

func TestReadBaseline_FailedReadIsNil(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ps        error
		inspect   error
		output    string
		wantCalls int
	}{
		{name: "ps fails", ps: errFakeOutput, wantCalls: 1},
		{name: "inspect fails", inspect: errFakeOutput, wantCalls: 2},
		{name: "inspect misses a container", output: strings.SplitAfter(baselineInspect, "\n")[1], wantCalls: 2},
		{name: "inspect misses a second replica", output: withoutLine(baselineInspect, "id-web-2"), wantCalls: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &recordingRunner{outputFn: func(_ int, args []string) ([]byte, error) {
				if args[0] == "inspect" {
					return []byte(tc.output), tc.inspect
				}
				return []byte(baselinePS), tc.ps
			}}
			d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir()})

			var got map[string]ServiceBaseline
			logs := captureLogAt(t, slog.LevelWarn, func(t *testing.T) {
				got = d.readBaseline(context.Background(), newStackRun(config.Stack{Name: "web"}, t.TempDir(), nil))
			})

			if got != nil {
				t.Errorf("readBaseline() = %+v, want nil", got)
			}
			if len(r.outputCalls) != tc.wantCalls {
				t.Errorf("reads = %v, want %d", r.outputCalls, tc.wantCalls)
			}
			if !strings.Contains(logs, "could not read the applied containers") {
				t.Errorf("log = %q, want the warning", logs)
			}
		})
	}
}

func TestReadBaseline_NilWithoutOutputter(t *testing.T) {
	r := &recordingRunner{}
	d := New(Config{Runner: r, StateDir: t.TempDir()})

	if got := d.readBaseline(context.Background(), newStackRun(config.Stack{Name: "web"}, t.TempDir(), nil)); got != nil {
		t.Errorf("readBaseline() = %+v, want nil", got)
	}
}

func TestRecordBaseline_EmptyReadKeepsPrevious(t *testing.T) {
	state := newEmptyState()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	state.recordBaseline("web", oldBaseline(), at)

	state.recordBaseline("web", nil, at.Add(time.Hour))
	state.recordBaseline("web", map[string]ServiceBaseline{}, at.Add(time.Hour))

	want := stackBaseline{RecordedAt: at, Services: oldBaseline()}
	if got := state.Baselines["web"]; !reflect.DeepEqual(got, want) {
		t.Errorf("baseline = %+v, want %+v", got, want)
	}
}

func TestForgetStack_DropsBaseline(t *testing.T) {
	state := newEmptyState()
	state.recordBaseline("web", oldBaseline(), time.Time{})
	state.recordBaseline("db", oldBaseline(), time.Time{})

	state.forgetStack("web")

	if _, ok := state.Baselines["web"]; ok {
		t.Error("forgetStack must drop the baseline")
	}
	assertBaseline(t, state, "db", oldBaseline())
}

func TestDeployStack_RecordsBaselineAfterSuccess(t *testing.T) {
	dir := t.TempDir()
	writeStack(t, dir, "web")
	r := &recordingRunner{outputFn: serveBaseline(nil)}
	log := argvLog(r)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir(), Now: func() time.Time { return at }})
	stack := config.Stack{Name: "web", OnDemandContainers: []string{"worker"}, Hooks: config.Hooks{PostDeploy: []string{"true"}}}
	state := newEmptyState()

	if err := d.deployStackIfChanged(context.Background(), stack, dir, "", nil, state); err != nil {
		t.Fatal(err)
	}

	want := stackBaseline{RecordedAt: at, Services: wantBaseline}
	if got := state.Baselines["web"]; !reflect.DeepEqual(got, want) {
		t.Errorf("baseline = %+v, want %+v", got, want)
	}
	stop := slices.IndexFunc(*log, func(a []string) bool { return a[0] == "stop" })
	hook := slices.IndexFunc(*log, func(a []string) bool { return slices.Contains(a, "true") })
	if hook < 0 || stop < hook || len(*log) < stop+3 {
		t.Fatalf("calls = %v, want the post hook, then the stop, then the reads", *log)
	}
	assertBaselineReads(t, (*log)[len(*log)-2:])
}

func TestDeployStack_FailedBeforeStartKeepsBaseline(t *testing.T) {
	dir := t.TempDir()
	writeStack(t, dir, "web")
	r := &recordingRunner{errOnCommand: "pull", outputFn: serveBaseline(nil)}
	log := argvLog(r)
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir()})
	state := newEmptyState()
	state.recordBaseline("web", oldBaseline(), time.Time{})

	err := d.deployStackIfChanged(context.Background(), config.Stack{Name: "web"}, dir, "", nil, state)

	if err == nil || !strings.Contains(err.Error(), "docker compose pull: simulated error for command: pull") {
		t.Fatalf("err = %v, want the failed pull", err)
	}
	// The failing pull returns before argvLog's hook, so the Run calls are asserted from the runner.
	if len(r.calls) != 1 || !slices.Contains(r.calls[0].args, "pull") {
		t.Errorf("commands = %v, want the pull only", r.calls)
	}
	if len(*log) != 0 {
		t.Errorf("reads = %v, want none", *log)
	}
	assertBaseline(t, state, "web", oldBaseline())
}

func TestDeployStack_SkippedStackRunsNoBaselineRead(t *testing.T) {
	dir := t.TempDir()
	writeStack(t, dir, "web")
	r := &recordingRunner{outputFn: serveBaseline(nil)}
	log := argvLog(r)
	var got []events.Status
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir(), EventSink: func(e events.DeployEvent) { got = append(got, e.Status) }})
	state := newEmptyState()
	stack := config.Stack{Name: "web"}
	if err := d.deployStackIfChanged(context.Background(), stack, dir, "", nil, state); err != nil {
		t.Fatal(err)
	}
	deployed := slices.Clone(*log)
	assertBaselineReads(t, deployed[len(deployed)-2:])

	if err := d.deployStackIfChanged(context.Background(), stack, dir, "", nil, state); err != nil {
		t.Fatal(err)
	}

	if got[len(got)-1] != events.StatusSkipped {
		t.Fatalf("statuses = %v, want a final skipped", got)
	}
	if !reflect.DeepEqual(*log, deployed) {
		t.Errorf("calls = %v, want no call beyond the deploy's %v", *log, deployed)
	}
}

func TestDeployStack_StillStartingDropsBaseline(t *testing.T) {
	env := newReadinessEnv(t)
	env.health(func(int) containerLine { return appContainer("running", "starting", 0) })
	env.state.recordBaseline("mystack", oldBaseline(), time.Time{})

	err := env.deploy(t, config.Stack{Name: "mystack", DeployHealthCheck: &config.HealthCheck{TimeoutSeconds: 60}})

	if !errors.Is(err, ErrNewVersionFailed) || errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want a held failure without rollback", err)
	}
	if _, ok := env.state.Baselines["mystack"]; ok {
		t.Error("a version left running must drop the baseline")
	}
}

// runRollout runs a rollout over a seeded record and returns the state it leaves.
func runRollout(t *testing.T, d *Deployer, run stackRun) (*persistedState, error) {
	t.Helper()
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	state := newEmptyState()
	state.recordBaseline("app", oldBaseline(), time.Time{})
	state.recordRunningImages("app", serviceImageByName{"web": "nginx:1@0123456789ab"})
	return state, d.rollout(context.Background(), run, compose, state)
}

func TestRollout_StillStartingNonRolledDropsBaseline(t *testing.T) {
	d, runner, run := rolloutSetup(t, rolloutCompose, func(c *Config) { c.Now = steppingClock(10 * time.Second) })
	run.stack.DeployHealthCheck = &config.HealthCheck{TimeoutSeconds: 30}
	runner.outputFn = func(int, []string) ([]byte, error) {
		return psArray(cl("db1", "db", "starting")), nil
	}

	state, err := runRollout(t, d, run)

	if !errors.Is(err, errStillStarting) {
		t.Fatalf("err = %v, want errStillStarting", err)
	}
	if dockerArgvMentions(runner.calls, "web=2") {
		t.Fatalf("docker calls = %v, want the run to stop before the cutover", dockerArgv(runner.calls))
	}
	if _, ok := state.Baselines["app"]; ok {
		t.Error("non-rolled services left running must drop the baseline")
	}
}

func TestRollout_StillStartingCanaryDropsBaseline(t *testing.T) {
	d, runner, run := rolloutSetup(t, slowHealthcheckCompose, func(c *Config) { c.Now = steppingClock(10 * time.Second) })
	runner.outputFn = withStackListing(startingCanary, cl("old1", "web", "healthy"))

	state, err := runRollout(t, d, run)

	if !errors.Is(err, errStillStarting) {
		t.Fatalf("err = %v, want errStillStarting", err)
	}
	if _, ok := state.Baselines["app"]; ok {
		t.Error("a canary left running must drop the baseline")
	}
}

func TestRollout_UnhealthyCanaryBesideAnUntouchedStackKeepsBaseline(t *testing.T) {
	d, runner, run := rolloutSetup(t, slowHealthcheckCompose)
	runner.outputFn = withStackListing(func(call int, _ []string) ([]byte, error) {
		if call == 0 {
			return psArray(cl("old1", "web", "healthy")), nil
		}
		return psArray(cl("old1", "web", "healthy"), cl("new1", "web", "unhealthy")), nil
	}, cl("old1", "web", "healthy"))

	state, err := runRollout(t, d, run)

	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want ErrRolledBack", err)
	}
	if b, ok := state.baselinesView()["app"]; !ok || b.Partial {
		t.Errorf("published baseline = %+v (%v), want the recorded one", b, ok)
	}
}

// The roll-forward's success records anew; with nothing to read, only the drop shows.
func TestRollback_DropsBaselineWhenRolledForward(t *testing.T) {
	env := newReadinessEnv(t)
	env.health(func(read int) containerLine {
		if read < 2 {
			return appContainer("running", "unhealthy", 0)
		}
		return appContainer("running", "healthy", 0)
	})
	env.state.recordBaseline("mystack", oldBaseline(), time.Time{})

	if err := env.deploy(t, config.Stack{Name: "mystack"}); err != nil {
		t.Fatal(err)
	}

	if got := len(upCalls(env.runner.calls)); got != 3 {
		t.Fatalf("up calls = %d, want deploy, rollback and roll-forward", got)
	}
	if _, ok := env.state.Baselines["mystack"]; ok {
		t.Error("a roll-forward must drop the restored version's baseline")
	}
}

func TestRollback_RecordsBaselineWhenRestored(t *testing.T) {
	env := newHeldEnv(t)
	env.runner.outputFn = serveBaseline(nil)
	env.failStart = true

	statuses, _ := env.run("signal")

	if !slices.Contains(statuses, events.StatusRolledBack) {
		t.Fatalf("statuses = %v, want rolled_back", statuses)
	}
	assertBaseline(t, env.state(), "signal", wantBaseline)
	if got := env.d.CurrentBaselines()["signal"].Services; !reflect.DeepEqual(got, wantBaseline) {
		t.Errorf("CurrentBaselines() = %+v, want %+v", got, wantBaseline)
	}
}

func TestRollback_DropsBaselineWhenSkipped(t *testing.T) {
	for _, policy := range []config.RollbackPolicy{config.RollbackNever, config.RollbackPatchOnly} {
		t.Run(string(policy), func(t *testing.T) {
			env := newPolicyEnv(t, policy, map[string]string{"db": "postgres:15"}, map[string]string{"db": "postgres:16"}, "")
			seedBaseline(t, env.d, "mystack")

			env.d.DeployAllStacks(context.Background(), env.cfg)

			if got := len(upArgs(env.runner.calls)); got != 1 {
				t.Fatalf("up calls = %d, want the failed one only", got)
			}
			if _, ok := loadTestState(t, env.d).Baselines["mystack"]; ok {
				t.Error("a version left running must drop the baseline")
			}
		})
	}
}

func TestRollback_DropsBaselineWhenItFails(t *testing.T) {
	env := newPolicyEnv(t, config.RollbackAlways, map[string]string{"db": "postgres:15"}, map[string]string{"db": "postgres:16"}, "")
	seedBaseline(t, env.d, "mystack")
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			return errors.New("port is already allocated")
		}
		return nil
	}

	env.d.DeployAllStacks(context.Background(), env.cfg)

	if got := len(upArgs(env.runner.calls)); got != 2 {
		t.Fatalf("up calls = %d, want the deploy and the failed rollback", got)
	}
	if _, ok := loadTestState(t, env.d).Baselines["mystack"]; ok {
		t.Error("a failed rollback must drop the baseline")
	}
}

func TestHealStack_RecordsBaselineAndSavesState(t *testing.T) {
	r := &recordingRunner{outputFn: serveBaseline(nil)}
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir(), Now: func() time.Time { return at }})
	cfg := healConfig(t, "web")
	recordDeployed(t, d, cfg, "web", "v1")

	if _, err := d.HealStack(context.Background(), cfg, "web", nil); err != nil {
		t.Fatal(err)
	}

	want := stackBaseline{RecordedAt: at, Services: wantBaseline}
	if got := loadTestState(t, d).Baselines["web"]; !reflect.DeepEqual(got, want) {
		t.Errorf("saved baseline = %+v, want %+v", got, want)
	}
	if got := d.CurrentBaselines()["web"].Services; !reflect.DeepEqual(got, wantBaseline) {
		t.Errorf("CurrentBaselines() = %+v, want %+v", got, wantBaseline)
	}
}

func TestHealStack_FailedUpKeepsBaseline(t *testing.T) {
	r := &recordingRunner{errOnCommand: "up", outputFn: serveBaseline(nil)}
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir()})
	cfg := healConfig(t, "web")
	recordDeployed(t, d, cfg, "web", "v1")
	seedBaseline(t, d, "web")

	ran, err := d.HealStack(context.Background(), cfg, "web", nil)

	if !ran || err == nil || !strings.Contains(err.Error(), "simulated error for command: up") {
		t.Fatalf("ran=%v err=%v, want the failed up", ran, err)
	}
	assertBaseline(t, loadTestState(t, d), "web", oldBaseline())
}

func TestSettleReverted_RecordsBaseline(t *testing.T) {
	env := newHeldEnv(t)
	holdThenRevert(t, env)
	env.runner.outputFn = serveBaseline(nil)
	from := len(env.runner.calls)

	env.run("signal")

	if got := upsSince(env, from); len(got) != 1 {
		t.Fatalf("up calls = %v, want the one converge", got)
	}
	assertBaseline(t, env.state(), "signal", wantBaseline)
}

func TestBaselinesView_PartialFromRunningImages(t *testing.T) {
	state := newEmptyState()
	digest := "nginx@sha256:" + strings.Repeat("ab", 32)
	state.recordRunningImages("web", serviceImageByName{"app": "nginx:1.27@0123456789ab", "pinned": digest, "bare": "redis:7"})
	state.recordRunningImages("db", serviceImageByName{"db": "postgres:16@0123456789ab"})
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	state.recordBaseline("db", wantBaseline, at)

	got := state.baselinesView()

	want := map[string]Baseline{
		"web": {Partial: true, Services: map[string]ServiceBaseline{
			"app":    {Image: "nginx:1.27", ImageID: "0123456789ab"},
			"pinned": {Image: digest},
			"bare":   {Image: "redis:7"},
		}},
		"db": {RecordedAt: at, Services: wantBaseline},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("baselinesView() = %+v, want %+v", got, want)
	}
}

func TestBaselinesView_NoPartialWhileAnotherVersionMayRun(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	partial := Baseline{Partial: true, Services: map[string]ServiceBaseline{"app": {Image: "nginx:1", ImageID: "0123456789ab"}}}
	recorded := Baseline{RecordedAt: at, Services: oldBaseline()}
	for name, tc := range map[string]struct {
		mark func(*persistedState)
		want map[string]Baseline
	}{
		"in neither list":  {func(*persistedState) {}, map[string]Baseline{"web": partial, "db": partial}},
		"unrestored":       {func(s *persistedState) { s.recordRestoreOutcome("web", true) }, map[string]Baseline{"db": partial}},
		"possibly running": {func(s *persistedState) { s.upSucceeded("web", "new-sha") }, map[string]Baseline{"db": partial}},
		"possibly running with a recorded baseline": {func(s *persistedState) {
			s.upSucceeded("web", "old-sha")
			s.recordBaseline("web", oldBaseline(), at)
		}, map[string]Baseline{"web": recorded, "db": partial}},
	} {
		t.Run(name, func(t *testing.T) {
			state := newEmptyState()
			for _, stack := range []string{"web", "db"} {
				state.recordRunningImages(stack, serviceImageByName{"app": "nginx:1@0123456789ab"})
			}
			tc.mark(state)

			if got := state.baselinesView(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("baselinesView() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDeployAllStacks_FailedVersionLeftRunningHasNoBaseline(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(config.RollbackNever)})
	state := env.state()
	state.recordRunningImages("signal", serviceImageByName{"app": "signal:1@0123456789ab"})
	state.recordBaseline("signal", oldBaseline(), time.Time{})
	if err := saveDeployState(env.stateDir, state); err != nil {
		t.Fatal(err)
	}
	env.failStart = true

	env.run("signal")

	if s := env.state(); !s.Unrestored["signal"] || s.RunningImages["signal"]["app"] != "signal:1@0123456789ab" {
		t.Fatalf("setup: unrestored = %v running_images = %v, want signal:2 left running and signal:1 still named", s.Unrestored, s.RunningImages)
	}
	if got, ok := env.d.CurrentBaselines()["signal"]; ok {
		t.Errorf("CurrentBaselines() has %+v, want none: signal:2 was left running", got)
	}
}

// A changed file outside the clone fails without a new commit, so the commits alone do not tell the versions apart.
func TestDeployAllStacks_FailedRollbackOfTheSameCommitHasNoBaseline(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "host.env")
	writeFile(t, envFile, "TAG=1\n")
	env := newHeldEnv(t, config.Stack{Name: "signal", EnvFiles: []string{envFile}})
	env.run("signal")
	env.reader.files["abc123:"+env.composePath] = []byte(composeWithImage("signal:2"))
	state := env.state()
	state.recordRunningImages("signal", serviceImageByName{"app": "signal:2@0123456789ab"})
	state.recordBaseline("signal", oldBaseline(), time.Time{})
	if err := saveDeployState(env.stateDir, state); err != nil {
		t.Fatal(err)
	}
	writeFile(t, envFile, "TAG=2\n")
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			return errors.New("port is already allocated")
		}
		return nil
	}
	from := len(env.runner.calls)

	env.run("signal")

	if got := len(upsSince(env, from)); got != 2 {
		t.Fatalf("up calls = %d, want the deploy and the failed rollback", got)
	}
	if h := env.state().Held["signal"]; h.Status != events.StatusFailed {
		t.Fatalf("setup: held = %+v, want failed", h)
	}
	if got, ok := env.d.CurrentBaselines()["signal"]; ok {
		t.Errorf("CurrentBaselines() has %+v, want none: neither up is known to have worked", got)
	}

	env.runner.failFn = nil
	env.runner.outputFn = serveBaseline(nil)
	writeFile(t, envFile, "TAG=1\n")
	env.run("signal")

	if got := env.d.CurrentBaselines()["signal"].Services; !reflect.DeepEqual(got, wantBaseline) {
		t.Errorf("CurrentBaselines() after the revert = %+v, want %+v", got, wantBaseline)
	}
}

func TestCurrentBaselines_IsACopy(t *testing.T) {
	r := &recordingRunner{}
	d := New(Config{Runner: r, StateDir: t.TempDir()})
	if got := d.CurrentBaselines(); got == nil || len(got) != 0 {
		t.Fatalf("CurrentBaselines() without state = %+v, want an empty map", got)
	}
	state := newEmptyState()
	state.recordBaseline("web", map[string]ServiceBaseline{"app": {Containers: 1, Networks: []string{"web"}}}, time.Time{})
	if err := saveDeployState(d.stateDir, state); err != nil {
		t.Fatal(err)
	}
	d = New(Config{Runner: r, StateDir: d.stateDir})

	d.CurrentBaselines()["web"].Services["app"].Networks[0] = "changed"
	delete(d.CurrentBaselines()["web"].Services, "app")

	if got := d.CurrentBaselines()["web"].Services["app"].Networks; !slices.Equal(got, []string{"web"}) {
		t.Errorf("networks = %v, want the published ones", got)
	}
}

func TestState_Version3LoadsAndSavesAsVersion5(t *testing.T) {
	dir := t.TempDir()
	body := `version: 3
last_deployed_commit: abc
stack_commits:
    web: abc
held:
    web:
        fingerprint: f
        since: 2026-01-01T00:00:00Z
        status: failed
unrestored:
    web: true
possibly_running:
    web:
        - abc
stacks:
    web:
        ` + filepath.Join("/repo", "compose.yml") + `: h1
images:
    web:
        app: nginx:1
running_images:
    web:
        app: nginx:1@0123456789ab
project_dirs:
    web: /srv/web
nixos_rebuild_in_flight:
    - flake.nix
`
	writeRawState(t, dir, body)
	loaded, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != 5 || len(loaded.Baselines) != 0 {
		t.Fatalf("version = %d baselines = %v, want 5 and none", loaded.Version, loaded.Baselines)
	}
	if err := saveDeployState(dir, loaded); err != nil {
		t.Fatal(err)
	}
	again, err := loadPersistedDeployState(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, loaded) {
		t.Errorf("round trip = %+v, want %+v", again, loaded)
	}
	if again.baseCommitFor("web") != "abc" || again.RunningImages["web"]["app"] != "nginx:1@0123456789ab" || !again.Unrestored["web"] || again.Held["web"].Fingerprint != "f" || again.ProjectDirs["web"] != "/srv/web" {
		t.Errorf("fields lost: %+v", again)
	}
}

func TestState_Version6IsRefused(t *testing.T) {
	dir := t.TempDir()
	writeRawState(t, dir, "version: 6\n")

	_, err := loadPersistedDeployState(dir, "")

	if !errors.Is(err, ErrStateIncompatible) {
		t.Fatalf("err = %v, want ErrStateIncompatible", err)
	}
}

// writeStack writes stack name's compose file under base.
func writeStack(t *testing.T, base, name string) {
	t.Helper()
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), composeWithImage("nginx:1"))
}

func TestReadBaseline_LeavesOutOneOffContainers(t *testing.T) {
	ps := strings.TrimSuffix(baselinePS, "]") + "," + oneOff("running", 0) + `,{"ID":"id-migrate","Name":"s-migrate-run-1","Service":"migrate","State":"running","Image":"migrate:1","Labels":{"com.docker.compose.oneoff":"True"}}]`
	r := &recordingRunner{outputFn: func(_ int, args []string) ([]byte, error) {
		if args[0] == "inspect" {
			return []byte(baselineInspect), nil
		}
		return []byte(ps), nil
	}}
	d := New(Config{Runner: r, Outputter: r, StateDir: t.TempDir()})

	got := d.readBaseline(context.Background(), newStackRun(config.Stack{Name: "web"}, t.TempDir(), nil))

	if !reflect.DeepEqual(got, wantBaseline) {
		t.Errorf("readBaseline() = %+v, want %+v", got, wantBaseline)
	}
	var argv [][]string
	for _, c := range r.outputCalls {
		argv = append(argv, c.args)
	}
	assertBaselineReads(t, argv)
}
