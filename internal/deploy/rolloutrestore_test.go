package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const (
	restoreBaseCompose = `services:
  web:
    image: nginx:1.25
    healthcheck:
      test: ["CMD", "true"]
  db:
    image: postgres:16
`
	// restoreNewCompose upgrades db and adds cache beside the rolled web.
	restoreNewCompose = `services:
  web:
    image: nginx:1.26
    healthcheck:
      test: ["CMD", "true"]
  db:
    image: postgres:17
  cache:
    image: redis:7
`
)

// rolloutDocker models the containers of one stack, so a test asserts what runs after a failed rollout.
type rolloutDocker struct {
	runner     *recordingRunner
	containers map[string][]containerLine // by service
	recreates  map[string]bool            // services an up of the new version replaces
	unhealthy  map[string]bool            // services whose canary is unhealthy
	restored   []string                   // services of the restored compose files, read while the up is in flight
	failUp     func(args []string) error
	failReads  bool     // every whole-stack listing fails
	oneOffs    []string // JSON lines of `docker compose run` containers of web, which compose lists with --all only
}

func newRolloutDocker(runner *recordingRunner, ids map[string]string) *rolloutDocker {
	f := &rolloutDocker{runner: runner, containers: map[string][]containerLine{}, recreates: map[string]bool{}, unhealthy: map[string]bool{}}
	for service, id := range ids {
		f.containers[service] = []containerLine{cl(id, service, "healthy")}
	}
	runner.failFn = func(_ string, args []string) error { return f.apply(args) }
	runner.outputFn = func(_ int, args []string) ([]byte, error) { return f.list(args) }
	return f
}

// afterDashes returns the operands after "--", nil without any.
func afterDashes(args []string) []string {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[i+1:]
	}
	return nil
}

func (f *rolloutDocker) apply(args []string) error {
	switch {
	case args[0] == "rm":
		for service, lines := range f.containers {
			lines = slices.DeleteFunc(slices.Clone(lines), func(c containerLine) bool { return c.ID == args[len(args)-1] })
			if f.containers[service] = lines; len(lines) == 0 {
				delete(f.containers, service)
			}
		}
	case !slices.Contains(args, "up"):
	case f.failUp != nil && f.failUp(args) != nil:
		return f.failUp(args)
	case slices.Contains(args, "--scale"):
		service := args[len(args)-1]
		health := "healthy"
		if f.unhealthy[service] {
			health = "unhealthy"
		}
		if i := slices.IndexFunc(f.containers[service], isStopped); i >= 0 {
			f.containers[service][i] = cl(f.containers[service][i].ID, service, health) // compose starts a stopped container before it creates one
			return nil
		}
		f.containers[service] = append(f.containers[service], cl("canary-"+service, service, health))
	case isDeployUp(args) && !slices.Contains(args, "--remove-orphans"): // names what the whole-stack up just brought up
	case isDeployUp(args):
		f.up(afterDashes(args), "new-")
	default:
		return f.restore(args)
	}
	return nil
}

func (f *rolloutDocker) up(services []string, prefix string) {
	for _, service := range services {
		if f.recreates[service] {
			f.containers[service] = []containerLine{cl(prefix+service, service, "healthy")}
		}
	}
}

// restore ups the restored compose files: the listed services, or all of them, and removes the orphans.
func (f *rolloutDocker) restore(args []string) error {
	f.restored = nil
	for i, arg := range args {
		if arg != "-f" {
			continue
		}
		cf, err := parseComposeFile(args[i+1])
		if err != nil {
			return err
		}
		f.restored = append(f.restored, cf.servicesExcept(nil)...)
	}
	services := afterDashes(args)
	if len(services) == 0 && !slices.Contains(args, "--no-recreate") {
		services = f.restored
	}
	f.up(services, "restored-")
	for _, service := range services {
		if lines := f.containers[service]; len(lines) > 1 {
			f.containers[service] = lines[:1] // an up scales back to one container
		}
	}
	for service := range f.containers {
		if slices.Contains(args, "--remove-orphans") && !slices.Contains(f.restored, service) {
			delete(f.containers, service)
		}
	}
	return nil
}

func isStopped(c containerLine) bool { return c.State != "running" }

func (f *rolloutDocker) list(args []string) ([]byte, error) {
	if !slices.Contains(args, "ps") {
		return nil, nil
	}
	services := afterDashes(args)
	if f.failReads && len(services) == 0 {
		return nil, errors.New("docker is busy")
	}
	var lines []containerLine
	for _, service := range slices.Sorted(maps.Keys(f.containers)) {
		if len(services) > 0 && !slices.Contains(services, service) {
			continue
		}
		for _, c := range f.containers[service] {
			if slices.Contains(args, "--all") || !isStopped(c) {
				lines = append(lines, c)
			}
		}
	}
	out := []string{string(psArray(lines...))}
	if slices.Contains(args, "--all") && (len(services) == 0 || slices.Contains(services, "web")) {
		out = nil
		for _, l := range lines {
			b, err := json.Marshal(l)
			if err != nil {
				return nil, err
			}
			out = append(out, string(b))
		}
		out = append(out, f.oneOffs...)
	}
	return []byte(strings.Join(out, "\n")), nil
}

// ids returns the container IDs that run, by service.
func (f *rolloutDocker) ids() map[string]string {
	out := map[string]string{}
	for service, lines := range f.containers {
		var ids []string
		for _, c := range lines {
			ids = append(ids, c.ID)
		}
		out[service] = strings.Join(ids, ",")
	}
	return out
}

// restoreUps returns the ups of a restored compose file, from the subcommand on.
func (f *rolloutDocker) restoreUps() []string {
	var out []string
	for _, argv := range dockerArgv(f.runner.calls) {
		if slices.Contains(argv, "up") && !isDeployUp(argv) {
			out = append(out, strings.Join(argv[slices.Index(argv, "up"):], " "))
		}
	}
	return out
}

// failedRolloutEnv is a stack whose clone holds next while base-sha holds base, with web rolled and its canary unhealthy.
type failedRolloutEnv struct {
	d      *Deployer
	docker *rolloutDocker
	run    stackRun
	cr     *fakeCommitReader
	state  *persistedState
}

func newFailedRolloutEnv(t *testing.T, base, next string, ids map[string]string) *failedRolloutEnv {
	t.Helper()
	cr := &fakeCommitReader{files: map[string][]byte{}}
	d, runner, run := rolloutSetup(t, next, func(c *Config) { c.CommitReader = cr })
	cr.files["base-sha:"+run.composePath] = []byte(base)
	env := &failedRolloutEnv{d: d, docker: newRolloutDocker(runner, ids), run: run, cr: cr, state: newEmptyState()}
	env.docker.unhealthy["web"] = true
	env.state.LastDeployedCommit = "base-sha"
	env.state.recordBaseline("app", oldBaseline(), d.now())
	return env
}

func (env *failedRolloutEnv) rollout(t *testing.T) error {
	t.Helper()
	compose, err := parseComposeFile(env.run.composePath)
	if err != nil {
		t.Fatal(err)
	}
	return env.d.rollout(context.Background(), env.run, compose, env.state)
}

func assertIDs(t *testing.T, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("containers = %v, want %v", got, want)
	}
}

func assertRestoreUps(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("restore ups = %q, want %q", got, want)
	}
}

func TestRollout_FirstCanaryFailureRestoresTheNonRolledServices(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db"})
	env.docker.recreates = map[string]bool{"db": true, "cache": true, "web": true}

	err := env.rollout(t)

	if !errors.Is(err, ErrRolledBack) || !errors.Is(err, ErrNewVersionFailed) {
		t.Fatalf("err = %v, want ErrRolledBack and a held change", err)
	}
	if strings.Contains(err.Error(), "left on the new version") {
		t.Errorf("a completed restore leaves nothing on the new version; err = %v", err)
	}
	assertRestoreUps(t, env.docker.restoreUps(), "up -d --remove-orphans --no-deps -- db")
	assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": "restored-db"})
	if dockerArgvMentions(env.docker.runner.calls, "old-web") {
		t.Errorf("the serving container must not be stopped; docker calls = %v", dockerArgv(env.docker.runner.calls))
	}
}

func TestRollout_FirstCanaryFailureRemovesServicesOnlyTheNewVersionHas(t *testing.T) {
	webOnly := composeWithHealthcheck("nginx:1.25")
	webOnly = strings.Replace(webOnly, "app:", "web:", 1)
	env := newFailedRolloutEnv(t, webOnly, restoreNewCompose, map[string]string{"web": "old-web"})
	env.docker.recreates = map[string]bool{"db": true, "cache": true, "web": true}

	err := env.rollout(t)

	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want ErrRolledBack", err)
	}
	// Naming no service would up them all, so nothing may be recreated.
	assertRestoreUps(t, env.docker.restoreUps(), "up -d --remove-orphans --no-recreate")
	assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web"})
}

func TestRollout_FirstCanaryFailureRestoresAServiceTheNewVersionRemoved(t *testing.T) {
	webOnly := strings.Replace(composeWithHealthcheck("nginx:1.26"), "app:", "web:", 1)
	base := restoreBaseCompose + "  cron:\n    image: cron:1\n"
	env := newFailedRolloutEnv(t, base, webOnly+"  db:\n    image: postgres:16\n", map[string]string{"web": "old-web", "db": "old-db", "cron": "old-cron"})
	env.docker.recreates = map[string]bool{"cron": true}
	env.docker.failUp = func(args []string) error {
		if isDeployUp(args) && !slices.Contains(args, "--scale") {
			delete(env.docker.containers, "cron") // --remove-orphans
		}
		return nil
	}

	if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("err = %v, want ErrRolledBack", err)
	}
	assertRestoreUps(t, env.docker.restoreUps(), "up -d --remove-orphans --no-deps -- cron db")
	assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": "old-db", "cron": "restored-cron"})
}

func TestRollout_FirstCanaryFailureWithNothingElseChangedRestoresNothing(t *testing.T) {
	for _, policy := range []config.RollbackPolicy{config.RollbackAlways, config.RollbackNever} {
		env := newFailedRolloutEnv(t, restoreBaseCompose, restoreBaseCompose, map[string]string{"web": "old-web", "db": "old-db"})
		env.run.stack.Rollback = rollbackPolicy(policy)

		if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
			t.Fatalf("policy %v: err = %v, want ErrRolledBack", policy, err)
		}
		assertRestoreUps(t, env.docker.restoreUps())
		assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": "old-db"})
		if _, ok := env.state.Baselines["app"]; !ok {
			t.Errorf("policy %v: the containers are the recorded ones, the baseline must stay", policy)
		}
	}
}

func TestRollout_FirstCanaryFailureWithRollbackDisabledNamesTheServices(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db", "cron": "old-cron"})
	env.docker.recreates = map[string]bool{"db": true, "cache": true}
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	env.docker.failUp = func(args []string) error {
		delete(env.docker.containers, "cron")
		return nil
	}

	err := env.rollout(t)

	if errors.Is(err, ErrRolledBack) || !errors.Is(err, errRestoreSkipped) {
		t.Fatalf("err = %v, want a held failure with the restore skipped", err)
	}
	if got := failureStatus(err); got != events.StatusFailed {
		t.Errorf("status = %q, want failed", got)
	}
	want := "; services left on the new version: cache, db; services the new version removed: cron"
	if !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %v, want it to end with %q", err, want)
	}
	assertRestoreUps(t, env.docker.restoreUps())
	if _, ok := env.state.Baselines["app"]; ok {
		t.Error("services left on the new version must drop the baseline")
	}
}

func TestRollout_FirstCanaryFailureWithoutABaseNamesTheServices(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db"})
	env.docker.recreates = map[string]bool{"db": true, "cache": true}
	env.state.LastDeployedCommit = ""

	err := env.rollout(t)

	if got := failureStatus(err); got != events.StatusFailed {
		t.Fatalf("status = %q, want failed; err = %v", got, err)
	}
	for _, want := range []string{"no previous commit available for rollback", "services left on the new version: cache, db"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
	}
}

// keepCanary adds the canary a deploy left behind that ran out of time, with the state that deploy saved.
func (env *failedRolloutEnv) keepCanary() {
	env.docker.containers["web"] = append(env.docker.containers["web"], cl("kept-web", "web", "healthy"))
	env.state.upStarting("app", "earlier-sha")
	env.state.recordRestoreOutcome("app", true)
}

func TestRollout_FailureRemovesACanaryKeptByAnEarlierDeploy(t *testing.T) {
	failDB := func(args []string) error {
		if isDeployUp(args) && !slices.Contains(args, "--scale") {
			return errors.New("db does not start")
		}
		return nil
	}
	for _, tc := range []struct {
		name   string
		next   string
		failUp func(args []string) error
		setup  func(env *failedRolloutEnv)
		wantDB string
	}{
		{name: "second canary fails", next: restoreNewCompose, wantDB: "restored-db"},
		{name: "another service fails first", next: restoreNewCompose, failUp: failDB, wantDB: "restored-db"},
		{name: "nothing else changed", next: restoreBaseCompose, wantDB: "old-db"},
		{name: "after an attempted restore that failed", next: restoreBaseCompose, wantDB: "old-db",
			setup: func(env *failedRolloutEnv) { env.state.recordRestoreOutcome("app", false) }},
		{name: "only marked unrestored", next: restoreBaseCompose, wantDB: "old-db",
			setup: func(env *failedRolloutEnv) { env.state.runsRecordedVersion("app") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFailedRolloutEnv(t, restoreBaseCompose, tc.next, map[string]string{"web": "old-web", "db": "old-db"})
			if tc.next == restoreNewCompose {
				env.docker.recreates = map[string]bool{"db": true, "cache": true}
			}
			env.docker.failUp = tc.failUp
			env.keepCanary()
			if tc.setup != nil {
				tc.setup(env)
			}

			if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
				t.Fatalf("err = %v, want ErrRolledBack", err)
			}
			assertRestoreUps(t, env.docker.restoreUps(), "up -d --remove-orphans", "up -d --no-deps -- web")
			assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": tc.wantDB})
			if env.state.Unrestored["app"] {
				t.Error("the restored stack must not stay marked unrestored")
			}
		})
	}
}

func TestRollout_FailureWithAKeptCanaryAndRollbackDisabledIsNotRolledBack(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreBaseCompose, map[string]string{"web": "old-web", "db": "old-db"})
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	env.keepCanary()

	err := env.rollout(t)

	if got := failureStatus(err); got != events.StatusFailed || !errors.Is(err, errRestoreSkipped) {
		t.Fatalf("status = %q, err = %v, want failed with the restore skipped", got, err)
	}
	if want := "; an earlier failed deploy may have left more services on its version"; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %v, want it to end with %q", err, want)
	}
	assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web,kept-web", "db": "old-db"})
}

// A removed canary leaves the recorded version running, so it must not count as a kept one next time.
func TestRollout_SecondCanaryFailureInARowRestoresNothing(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreBaseCompose, map[string]string{"web": "old-web", "db": "old-db"})
	env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)
	for _, commit := range []string{"new-1", "new-2"} {
		env.run.commit = commit
		if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
			t.Fatalf("%s: err = %v, want ErrRolledBack", commit, err)
		}
		if got, ok := env.state.PossiblyRunning["app"]; ok {
			t.Errorf("%s: possibly running = %v, want no entry", commit, got)
		}
	}
	assertRestoreUps(t, env.docker.restoreUps())
}

// A successful restore leaves the base version running, so the next canary failure has nothing to restore.
func TestRollout_CanaryFailureAfterARestoreRestoresNothing(t *testing.T) {
	for _, policy := range []config.RollbackPolicy{config.RollbackAlways, config.RollbackPatchOnly, config.RollbackNever} {
		t.Run(string(policy), func(t *testing.T) {
			env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db"})
			env.docker.recreates = map[string]bool{"db": true, "cache": true}
			env.run.commit = "new-1"
			if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
				t.Fatalf("setup: err = %v, want ErrRolledBack", err)
			}
			restored := []string{"up -d --remove-orphans --no-deps -- db"}
			assertRestoreUps(t, env.docker.restoreUps(), restored...)

			writeFile(t, env.run.composePath, restoreBaseCompose)
			env.docker.recreates = nil
			env.run.commit = "new-2"
			env.run.stack.Rollback = rollbackPolicy(policy)
			err := env.rollout(t)

			if got := failureStatus(err); got != events.StatusRolledBack || errors.Is(err, errRestoreSkipped) {
				t.Fatalf("status = %q, err = %v, want rolled_back", got, err)
			}
			assertRestoreUps(t, env.docker.restoreUps(), restored...)
			assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": "restored-db"})
			if got, want := env.state.PossiblyRunning["app"], []string{"base-sha"}; !slices.Equal(got, want) {
				t.Errorf("possibly running = %v, want %v as the restore left it", got, want)
			}
		})
	}
}

// Without a listing nothing proves which containers changed: the whole stack is restored, or every candidate named.
func TestRollout_FirstCanaryFailureWithUnreadableContainers(t *testing.T) {
	t.Run("restores the whole stack", func(t *testing.T) {
		env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db"})
		env.docker.recreates = map[string]bool{"db": true, "cache": true}
		env.docker.failReads = true

		if err := env.rollout(t); !errors.Is(err, ErrRolledBack) {
			t.Fatalf("err = %v, want ErrRolledBack", err)
		}
		assertRestoreUps(t, env.docker.restoreUps(), "up -d --remove-orphans", "up -d --no-deps -- web")
		assertIDs(t, env.docker.ids(), map[string]string{"web": "old-web", "db": "restored-db"})
	})
	t.Run("names every service outside the rollout", func(t *testing.T) {
		env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db"})
		env.docker.failReads = true
		env.run.stack.Rollback = rollbackPolicy(config.RollbackNever)

		err := env.rollout(t)

		if errors.Is(err, ErrRolledBack) || !strings.HasSuffix(err.Error(), "services left on the new version: cache, db") {
			t.Fatalf("err = %v, want a failure naming cache and db", err)
		}
	})
}

// A canary that was seen unhealthy must not replace the old container that still serves.
func TestRollout_UnhealthyRestoreAfterACanaryFailureDoesNotRollForward(t *testing.T) {
	env := newFailedRolloutEnv(t, restoreBaseCompose, restoreNewCompose, map[string]string{"web": "old-web", "db": "old-db"})
	env.docker.recreates = map[string]bool{"db": true, "cache": true, "web": true}
	env.run.stack.DeployHealthCheck = &config.HealthCheck{TimeoutSeconds: 1}
	env.docker.failUp = func(args []string) error {
		if !isDeployUp(args) {
			return errors.New("restored db does not start")
		}
		return nil
	}

	err := env.rollout(t)

	if !errors.Is(err, ErrRollbackUnhealthy) {
		t.Fatalf("err = %v, want ErrRollbackUnhealthy", err)
	}
	if len(env.docker.restoreUps()) != 1 {
		t.Fatalf("restore ups = %q, want the failed one", env.docker.restoreUps())
	}
	if got := env.docker.ids()["web"]; got != "old-web" {
		t.Errorf("web runs %q, want the old container to keep serving", got)
	}
}

func TestRestoreFlags_IncludeRestoresTheWholeStack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker-compose.yml")
	writeFile(t, path, "include:\n  - /srv/shared.yml\n"+restoreBaseCompose)
	run := stackRun{composePath: path, untouched: map[string]bool{"web": true}}

	if got, want := run.restoreFlags(), []string{"--remove-orphans"}; !slices.Equal(got, want) {
		t.Errorf("flags = %q, want %q: the included services are not known", got, want)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, want := run.restoreFlags(), []string{"--remove-orphans"}; !slices.Equal(got, want) {
		t.Errorf("unreadable file: flags = %q, want %q", got, want)
	}
}

func TestRestoreFlags_ChangedNetworkRecreatesTheWholeStack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker-compose.yml")
	writeFile(t, path, restoreBaseCompose)
	run := stackRun{composePath: path, untouched: map[string]bool{"web": true}, recreateContainers: true}

	if got, want := run.restoreFlags(), []string{"--remove-orphans"}; !slices.Equal(got, want) {
		t.Errorf("flags = %q, want %q", got, want)
	}
}

func TestContainerSnapshot_KeepsOnlyRunningUnchangedServices(t *testing.T) {
	before := containerSnapshot{"web": {"w1": true}, "api": {"a1": false}, "job": {"j1": true}}
	for _, tc := range []struct {
		name  string
		after containerSnapshot
		want  map[string]bool
	}{
		{name: "same running container", after: containerSnapshot{"web": {"w1": true}, "api": {"a1": false}}, want: map[string]bool{"web": true}},
		{name: "stopped since", after: containerSnapshot{"web": {"w1": false}}, want: map[string]bool{}},
		{name: "canary left behind", after: containerSnapshot{"web": {"w1": true, "w2": true}}, want: map[string]bool{}},
		{name: "unreadable", after: nil, want: map[string]bool{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// new was never deployed: absent on both sides is not kept.
			if got := tc.after.untouched(before, []string{"web", "api", "new"}); !maps.Equal(got, tc.want) {
				t.Errorf("untouched = %v, want %v", got, tc.want)
			}
		})
	}
}
