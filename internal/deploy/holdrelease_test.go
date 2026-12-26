package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

// psHeldVersion is the signal stack still running a held signal:3.
const psHeldVersion = `{"ID":"id-app","Name":"signal-app-1","Service":"app","State":"running","Image":"signal:3"}
`

// psWithOrphan adds a service the reverted compose file no longer has.
const psWithOrphan = `{"ID":"id-app","Name":"signal-app-1","Service":"app","State":"running","Image":"signal:2"}
{"ID":"id-runner","Name":"gitea_act_runner","Service":"act_runner","State":"running","Image":"gitea/act_runner:0.2.11"}
`

// psRecorded lists only the declared service at the recorded version.
const psRecorded = `{"ID":"id-app","Name":"signal-app-1","Service":"app","State":"running","Image":"signal:2"}
`

// holdThenRevert deploys signal:2, holds a failed signal:3 and writes signal:2 back.
func holdThenRevert(t *testing.T, env *heldEnv) {
	t.Helper()
	env.run("signal")
	writeFile(t, env.composePath, composeWithImage("signal:3"))
	env.failStart = true
	env.run("signal")
	if _, ok := env.state().Held["signal"]; !ok {
		t.Fatal("setup: the failed signal:3 must be held")
	}
	env.failStart = false
	writeFile(t, env.composePath, composeWithImage("signal:2"))
}

// serveContainers answers `ps` with before until an `up` runs, then with after; other reads answer empty.
func serveContainers(env *heldEnv, before, after string, err error) {
	from := len(env.runner.calls)
	env.runner.outputFn = func(_ int, args []string) ([]byte, error) {
		if !slices.Contains(args, "ps") {
			return nil, nil
		}
		if len(upsSince(env, from)) > 0 {
			return []byte(after), err
		}
		return []byte(before), err
	}
}

// upsSince returns the argv of every `up` since call index from.
func upsSince(env *heldEnv, from int) [][]string {
	var out [][]string
	for _, c := range env.runner.calls[from:] {
		if slices.Contains(c.args, "up") {
			out = append(out, c.args)
		}
	}
	return out
}

// removals returns the argv of every `docker rm` the runner has seen.
func removals(env *heldEnv) [][]string {
	var out [][]string
	for _, c := range env.runner.calls {
		if c.name == "docker" && len(c.args) > 0 && c.args[0] == "rm" {
			out = append(out, c.args)
		}
	}
	return out
}

// psReads counts the `ps` reads made since call index from.
func psReads(env *heldEnv, from int) int {
	n := 0
	for _, c := range env.runner.outputCalls[from:] {
		if slices.Contains(c.args, "ps") {
			n++
		}
	}
	return n
}

// convergeUp is the release's one compose call: a plain up with no health gate.
var convergeUp = []string{"compose", "up", "-d", "--remove-orphans"}

// With rollback off the failed version keeps running; a revert must bring the containers back, not just release the hold.
func TestDeployAllStacks_RevertOfHeldChangeConvergesToRecordedVersion(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(config.RollbackNever)})
	holdThenRevert(t, env)
	from := len(env.runner.calls)
	serveContainers(env, psHeldVersion, psRecorded, nil)

	statuses, _ := env.run("signal")

	if got := upsSince(env, from); !slices.EqualFunc(got, [][]string{convergeUp}, slices.Equal) {
		t.Fatalf("up calls = %v, want exactly %v", got, convergeUp)
	}
	if !slices.Equal(statuses, []events.Status{events.StatusSuccess}) {
		t.Fatalf("statuses %v, want exactly [success] naming the restored version", statuses)
	}
	want := []events.ServiceImageChange{{Service: "app", Old: "signal:3", New: "signal:2"}}
	if got := env.emitted[len(env.emitted)-1].ImageChanges; !slices.Equal(got, want) {
		t.Errorf("image changes = %+v, want %+v", got, want)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("the revert must release the hold once the stack converged")
	}
	if got := env.state().RunningImages["signal"]["app"]; got != "signal:2" {
		t.Errorf("recorded running image = %q, want signal:2 as the next deploy's baseline", got)
	}
}

// A failed converge keeps the hold and must not move the stack's base commit; a successful one does.
func TestDeployAllStacks_FailedReleaseConvergeLeavesStackUnsettled(t *testing.T) {
	env := newHeldEnv(t)
	holdThenRevert(t, env)
	base := env.state().StackCommits["signal"]
	env.reader.head = "newer-sha"

	env.failStart = true
	statuses, _ := env.run("signal")
	if !slices.Equal(statuses, []events.Status{events.StatusFailed}) {
		t.Fatalf("statuses %v, want exactly [failed] for the converge", statuses)
	}
	if _, ok := env.state().Held["signal"]; !ok {
		t.Error("a failed converge must keep the hold")
	}
	if got := env.state().StackCommits["signal"]; got != base {
		t.Errorf("stack base = %q after a failed converge, want unchanged %q", got, base)
	}

	env.failStart = false
	env.run("signal")
	if got := env.state().StackCommits["signal"]; got != "newer-sha" {
		t.Errorf("stack base = %q after the converge succeeded, want newer-sha", got)
	}
}

func TestDeployAllStacks_RevertOfHeldChangeRemovesOrphanedService(t *testing.T) {
	env := newHeldEnv(t)
	holdThenRevert(t, env)
	from := len(env.runner.calls)
	serveContainers(env, psWithOrphan, psRecorded, nil)

	statuses, _ := env.run("signal")

	if got := upsSince(env, from); !slices.EqualFunc(got, [][]string{convergeUp}, slices.Equal) {
		t.Fatalf("up calls = %v, want exactly %v", got, convergeUp)
	}
	if got := removals(env); len(got) != 0 {
		t.Errorf("docker rm calls = %v, want none: the up removes orphans", got)
	}
	if !slices.Equal(statuses, []events.Status{events.StatusSuccess}) {
		t.Fatalf("statuses %v, want exactly [success] naming the removal", statuses)
	}
	want := []events.ServiceImageChange{{Service: "act_runner", Old: "gitea/act_runner:0.2.11"}}
	if got := env.emitted[len(env.emitted)-1].ImageChanges; !slices.Equal(got, want) {
		t.Errorf("image changes = %+v, want %+v", got, want)
	}
}

func TestDeployAllStacks_RevertOfRolledBackChangeIsSkipped(t *testing.T) {
	env := newHeldEnv(t)
	holdThenRevert(t, env)
	from := len(env.runner.calls)
	serveContainers(env, psRecorded, psRecorded, nil)

	statuses, _ := env.run("signal")

	if got := upsSince(env, from); len(got) != 1 {
		t.Fatalf("up calls = %v, want the one converge", got)
	}
	if !slices.Equal(statuses, []events.Status{events.StatusSkipped}) {
		t.Errorf("statuses %v, want [skipped]", statuses)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("the revert must release the hold")
	}
}

// The converge is tied to releasing a hold, not paid every tick.
func TestDeployAllStacks_UnheldSkipMakesNoUp(t *testing.T) {
	env := newHeldEnv(t)
	env.run("signal")
	from, fromReads := len(env.runner.calls), len(env.runner.outputCalls)
	serveContainers(env, psWithOrphan, psRecorded, nil)

	statuses, _ := env.run("signal")

	if !slices.Equal(statuses, []events.Status{events.StatusSkipped}) {
		t.Fatalf("statuses %v, want [skipped]", statuses)
	}
	if got := upsSince(env, from); len(got) != 0 {
		t.Errorf("up calls = %v, want none for an unheld skip", got)
	}
	if n := psReads(env, fromReads); n != 0 {
		t.Errorf("ps reads = %d, want none for an unheld skip", n)
	}
}

// Releasing on a failed converge would leave the held version running for good.
func TestDeployAllStacks_FailedConvergeKeepsHold(t *testing.T) {
	env := newHeldEnv(t)
	holdThenRevert(t, env)
	from := len(env.runner.calls)
	serveContainers(env, psHeldVersion, psRecorded, nil)
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			return errors.New("port is already allocated")
		}
		return nil
	}

	statuses, _ := env.run("signal")

	if got := upsSince(env, from); len(got) != 1 {
		t.Fatalf("up calls = %v, want the one failed attempt", got)
	}
	if !slices.Equal(statuses, []events.Status{events.StatusFailed}) {
		t.Fatalf("statuses %v, want [failed]", statuses)
	}
	if _, ok := env.state().Held["signal"]; !ok {
		t.Error("a failed converge must keep the hold so the next tick retries")
	}
}

func TestDeployAllStacks_FailedContainerReadStillConverges(t *testing.T) {
	env := newHeldEnv(t)
	holdThenRevert(t, env)
	from := len(env.runner.calls)
	serveContainers(env, "", "", errors.New("required variable TOKEN is missing a value"))

	statuses, _ := env.run("signal")

	if got := upsSince(env, from); !slices.EqualFunc(got, [][]string{convergeUp}, slices.Equal) {
		t.Fatalf("up calls = %v, want exactly %v", got, convergeUp)
	}
	if !slices.Equal(statuses, []events.Status{events.StatusSkipped}) {
		t.Fatalf("statuses %v, want [skipped]", statuses)
	}
	if _, ok := env.state().Held["signal"]; ok {
		t.Error("a failed read must not keep the hold once the up converged")
	}
}

func TestDeployAllStacks_ConvergeStopsOnDemandContainersAgain(t *testing.T) {
	env := newHeldEnv(t, config.Stack{Name: "signal", OnDemandContainers: []string{"signal-worker"}})
	holdThenRevert(t, env)
	from := len(env.runner.calls)
	serveContainers(env, psHeldVersion, psRecorded, nil)

	env.run("signal")

	var tail [][]string
	for _, c := range env.runner.calls[from:] {
		tail = append(tail, c.args)
	}
	want := [][]string{convergeUp, {"stop", "--", "signal-worker"}}
	if !slices.EqualFunc(tail, want, slices.Equal) {
		t.Errorf("calls = %v, want %v", tail, want)
	}
}

// The held build carries the same tag, so a plain up would keep running it; no --pull, so no base image moves.
func TestDeployAllStacks_ConvergeRebuildsBuiltImages(t *testing.T) {
	env := newHeldEnv(t)
	dir := filepath.Dir(env.composePath)
	writeFile(t, env.composePath, "services:\n  app:\n    build: .\n")
	dockerfile := filepath.Join(dir, "Dockerfile")
	writeFile(t, dockerfile, "FROM nginx:1.27\n")
	env.run("signal")
	writeFile(t, dockerfile, "FROM nginx:1.29\n")
	env.failStart = true
	env.run("signal")
	if _, ok := env.state().Held["signal"]; !ok {
		t.Fatal("setup: the failed Dockerfile change must be held")
	}
	env.failStart = false
	writeFile(t, dockerfile, "FROM nginx:1.27\n")
	from := len(env.runner.calls)

	env.run("signal")

	ups := upsSince(env, from)
	if len(ups) != 1 {
		t.Fatalf("up calls = %v, want the one converge", ups)
	}
	if !slices.Contains(ups[0], "--build") || slices.Contains(ups[0], "--pull") {
		t.Errorf("converge up = %v, want --build without --pull", ups[0])
	}
}

// A held remote build carries the same tag too, and no Dockerfile in the clone shows it.
func TestDeployAllStacks_ConvergeRebuildsARemoteBuild(t *testing.T) {
	env := newHeldEnv(t)
	remote := func(ref string) string {
		return "services:\n  app:\n    build: https://git.example.com/app.git#" + ref + "\n"
	}
	writeFile(t, env.composePath, remote("v1"))
	env.run("signal")
	writeFile(t, env.composePath, remote("v2"))
	env.failStart = true
	env.run("signal")
	if _, ok := env.state().Held["signal"]; !ok {
		t.Fatal("setup: the failed build change must be held")
	}
	env.failStart = false
	writeFile(t, env.composePath, remote("v1"))
	from := len(env.runner.calls)

	env.run("signal")

	want := append(slices.Clone(convergeUp), "--build")
	if ups := upsSince(env, from); !slices.EqualFunc(ups, [][]string{want}, slices.Equal) {
		t.Errorf("up calls = %v, want %v", ups, want)
	}
}

// shutdownThenRevert deploys signal:2, cuts the up of signal:3 short by a shutdown and writes signal:2 back.
func shutdownThenRevert(t *testing.T, env *heldEnv) {
	t.Helper()
	env.run("signal")
	writeFile(t, env.composePath, composeWithImage("signal:3"))
	env.reader.head = "new-sha"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env.runner.failFn = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			cancel()
			return context.Canceled
		}
		return nil
	}
	env.d.DeployAllStacks(ctx, env.cfg)
	state := env.state()
	if _, held := state.Held["signal"]; held || !slices.Equal(state.PossiblyRunning["signal"], []string{"abc123", "new-sha"}) {
		t.Fatalf("setup: held = %t possibly_running = %v, want no hold and both versions", held, state.PossiblyRunning)
	}
	if b, ok := env.d.CurrentBaselines()["signal"]; ok {
		t.Fatalf("setup: baseline = %+v, want none while either version may run", b)
	}
	env.runner.failFn = nil
	writeFile(t, env.composePath, composeWithImage("signal:2"))
	env.reader.head = "revert-sha"
}

// A shutdown stores no hold, yet the reverted version may still run, uncompared.
func TestDeployAllStacks_RevertAfterAShutdownConvergesAndIsComparedAgain(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy config.RollbackPolicy
		paused bool
	}{
		{name: "rollback on", policy: config.RollbackAlways},
		{name: "rollback off", policy: config.RollbackNever},
		{name: "autosync off", policy: config.RollbackAlways, paused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newHeldEnv(t, config.Stack{Name: "signal", Rollback: rollbackPolicy(tc.policy)})
			shutdownThenRevert(t, env)
			if tc.paused {
				off := false
				env.d.autosync = autosync.NewController(&off, nil)
			}
			if got := env.d.isPaused("signal"); got != tc.paused {
				t.Fatalf("setup: paused = %t, want %t", got, tc.paused)
			}
			env.runner.outputFn = serveBaseline(nil)
			from := len(env.runner.calls)

			env.run("signal")

			if got := upsSince(env, from); !slices.EqualFunc(got, [][]string{convergeUp}, slices.Equal) {
				t.Fatalf("up calls = %v, want exactly %v", got, convergeUp)
			}
			if got := env.d.CurrentBaselines()["signal"].Services; !reflect.DeepEqual(got, wantBaseline) {
				t.Errorf("CurrentBaselines() = %+v, want %+v", got, wantBaseline)
			}
			state := env.state()
			if _, listed := state.PossiblyRunning["signal"]; listed || state.Unrestored["signal"] {
				t.Errorf("possibly_running = %v unrestored = %v, want signal in neither", state.PossiblyRunning, state.Unrestored)
			}
			if got := state.StackCommits["signal"]; got != "revert-sha" {
				t.Errorf("stack base = %q, want revert-sha", got)
			}

			from = len(env.runner.calls)
			statuses, _ := env.run("signal")
			if got := upsSince(env, from); len(got) != 0 || !slices.Equal(statuses, []events.Status{events.StatusSkipped}) {
				t.Errorf("next run: ups %v statuses %v, want a plain skip", got, statuses)
			}
		})
	}
}

func TestDeployAllStacks_FailedConvergeAfterAShutdownIsRetried(t *testing.T) {
	env := newHeldEnv(t)
	shutdownThenRevert(t, env)
	env.failStart = true
	env.runner.failFn = func(_ string, args []string) error {
		if env.failStart && isDeployUp(args) {
			return errors.New("port is already allocated")
		}
		return nil
	}

	statuses, ups := env.run("signal")

	if ups != 1 || !slices.Equal(statuses, []events.Status{events.StatusFailed}) {
		t.Fatalf("statuses %v ups %d, want one failed converge", statuses, ups)
	}
	if state := env.state(); len(state.PossiblyRunning["signal"]) == 0 || state.StackCommits["signal"] != "abc123" {
		t.Errorf("possibly_running = %v base = %q, want both kept for the retry", state.PossiblyRunning, state.StackCommits["signal"])
	}

	env.failStart = false
	if _, ups = env.run("signal"); ups != 1 {
		t.Errorf("next run: %d ups, want the converge retried", ups)
	}
	if state := env.state(); len(state.PossiblyRunning) != 0 {
		t.Errorf("possibly_running = %v, want none after the converge", state.PossiblyRunning)
	}
}
