package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

const (
	builtBehindEdge = "services:\n  web:\n    build: .\n    image: web:1\n    profiles: [edge]\n  db:\n    image: db:1\n"
	webBehindEdge   = `{"services":{"web":{"profiles":["edge"],"build":{"context":"."}}}}`
)

// composeAnswers fakes what compose config says: the active services, and each named service.
func composeAnswers(active string, named map[string]string, fail error) func([]string) ([]byte, error) {
	return func(args []string) ([]byte, error) {
		switch {
		case fail != nil:
			return nil, fail
		case slices.Contains(args, "--services"):
			return []byte(active), nil
		}
		if out, ok := named[args[len(args)-1]]; ok {
			return []byte(out), nil
		}
		return nil, errors.New("unexpected config read of " + args[len(args)-1])
	}
}

func dockerError(stderr string) error {
	return &command.ExitError{Err: errors.New("exit status 1"), Tail: []string{stderr}}
}

// deployRolled deploys a stack that rolls the services, with a pre_deploy hook; the build fails, so nothing past it runs.
func deployRolled(t *testing.T, files map[string]string, rolled []string, answers func([]string) ([]byte, error)) (*recordingRunner, error) {
	t.Helper()
	d, runner, run := rolloutSetup(t, files["docker-compose.yml"])
	for name, content := range files {
		writeFile(t, filepath.Join(filepath.Dir(run.composePath), name), content)
	}
	run.stack.Rollout = nil
	if rolled != nil {
		run.stack.Rollout = &config.Rollout{Services: rolled}
	}
	run.stack.Hooks.PreDeploy = []string{"backup"}
	runner.composeConfig = answers
	runner.errOnCommand = "build"
	err := d.deployStackIfChanged(context.Background(), run.stack, filepath.Dir(filepath.Dir(run.composePath)), "", nil, newEmptyState())
	return runner, err
}

func TestDeployStack_RefusesARolledBuildBehindAnInactiveProfile(t *testing.T) {
	extending := strings.Replace(builtBehindEdge, "    build: .\n", "    extends: {file: base.yml, service: web}\n", 1)
	imageOnly := strings.Replace(builtBehindEdge, "    build: .\n", "", 1)
	api := `{"services":{"api":{"profiles":["a","b"],"build":{"context":"."}}}}`
	for _, tc := range []struct {
		name   string
		files  map[string]string
		rolled []string
		named  map[string]string
		want   []string
	}{
		{name: "in the compose file", files: map[string]string{"docker-compose.yml": builtBehindEdge}, rolled: []string{"web"},
			named: map[string]string{"web": webBehindEdge}, want: []string{`"web"`, `"edge"`}},
		{name: "built by the override", files: map[string]string{"docker-compose.yml": imageOnly, "compose.override.yml": "services:\n  web:\n    build: .\n"},
			rolled: []string{"web"}, named: map[string]string{"web": webBehindEdge}, want: []string{`"web"`, `"edge"`}},
		{name: "built through extends", files: map[string]string{"docker-compose.yml": extending, "base.yml": "services:\n  web:\n    build: .\n"},
			rolled: []string{"web"}, named: map[string]string{"web": webBehindEdge}, want: []string{`"web"`, `"edge"`}},
		{name: "every such service is named", files: map[string]string{"docker-compose.yml": builtBehindEdge + "  api:\n    build: .\n    profiles: [a, b]\n"},
			rolled: []string{"web", "api"}, named: map[string]string{"web": webBehindEdge, "api": api}, want: []string{`"web"`, `"edge"`, `"api"`, `"a", "b"`}},
		{name: "built by an included file", files: map[string]string{"docker-compose.yml": "include: [inc.yml]\nservices:\n  web:\n    image: web:1\n    profiles: [edge]\n", "inc.yml": "services:\n  web:\n    build: .\n"},
			rolled: []string{"web"}, named: map[string]string{"web": webBehindEdge}, want: []string{`"web"`, `"edge"`}},
		{name: "built by an override that only extends", files: map[string]string{"docker-compose.yml": imageOnly,
			"compose.override.yml": "services:\n  web:\n    extends: {file: base.yml, service: web}\n", "base.yml": "services:\n  web:\n    build: .\n"},
			rolled: []string{"web"}, named: map[string]string{"web": webBehindEdge}, want: []string{`"web"`, `"edge"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner, err := deployRolled(t, tc.files, tc.rolled, composeAnswers("db\n", tc.named, nil))

			if !errors.Is(err, errRolledBuildInactive) {
				t.Fatalf("err = %v, want the deploy refused", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to name %s", err, want)
				}
			}
			if len(runner.calls) != 0 {
				t.Errorf("commands = %v, want none: nothing may be built or changed", dockerArgv(runner.calls))
			}
		})
	}
}

func TestDeployStack_BuildsWhatIsNotARolledBuildBehindAnInactiveProfile(t *testing.T) {
	imageOnly := strings.Replace(builtBehindEdge, "    build: .\n", "", 1) + "  job:\n    build: .\n"
	unbuilt := map[string]string{"web": `{"services":{"web":{"profiles":["edge"]}}}`}
	for _, tc := range []struct {
		name, compose, active string
		rolled                []string
		named                 map[string]string
	}{
		{name: "the profile is active", compose: builtBehindEdge, active: "db\nweb\n", rolled: []string{"web"}},
		{name: "the rolled service is not built", compose: imageOnly, active: "db\njob\n", rolled: []string{"web"}, named: unbuilt},
		{name: "the service behind the profile is not rolled", compose: builtBehindEdge, active: "db\n", rolled: []string{"db"}},
		{name: "no rollout", compose: builtBehindEdge, active: "db\n"},
		{name: "extends without a build", compose: "services:\n  web:\n    extends: {file: base.yml, service: web}\n  job:\n    build: .\n",
			active: "job\n", rolled: []string{"web"}, named: unbuilt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner, err := deployRolled(t, map[string]string{"docker-compose.yml": tc.compose}, tc.rolled, composeAnswers(tc.active, tc.named, nil))

			if errors.Is(err, errRolledBuildInactive) {
				t.Fatalf("refused: %v", err)
			}
			if !slices.ContainsFunc(runner.calls, func(c runCall) bool { return slices.Contains(c.args, "build") }) {
				t.Errorf("commands = %v, err = %v, want the build reached", dockerArgv(runner.calls), err)
			}
			if tc.rolled == nil && len(runner.configCalls) != 0 {
				t.Errorf("config reads = %v, want none without rollout", dockerArgv(runner.configCalls))
			}
		})
	}
}

func TestDeployStack_ChangesNothingWhenComposeCannotTellTheProfiles(t *testing.T) {
	errDocker := dockerError("env file missing.env not found")

	runner, err := deployRolled(t, map[string]string{"docker-compose.yml": builtBehindEdge}, []string{"web"}, composeAnswers("", nil, errDocker))

	if !errors.Is(err, errDocker) {
		t.Fatalf("err = %v, want the failed read", err)
	}
	if len(runner.calls) != 0 {
		t.Errorf("commands = %v, want none", dockerArgv(runner.calls))
	}
}

const (
	recordedV1  = builtBehindEdge
	convergeArg = "compose up -d --remove-orphans --build -- db web"
)

var changedV2 = strings.Replace(builtBehindEdge, "db:1", "db:2", 1)

// refusedStack is a stack that rolls web, with v1 recorded and v2 in the clone.
type refusedStack struct {
	d      *Deployer
	runner *recordingRunner
	run    stackRun
	state  *persistedState
	events []events.DeployEvent
}

func newRefusedStack(t *testing.T) *refusedStack {
	t.Helper()
	s := &refusedStack{state: newEmptyState()}
	s.d, s.runner, s.run = rolloutSetup(t, recordedV1, func(c *Config) {
		c.EventSink = func(e events.DeployEvent) { s.events = append(s.events, e) }
	})
	t.Cleanup(func() { metrics.StackConfigError.DeleteLabelValues(s.run.stack.Name) })
	prep, err := s.d.prepareStackRun(context.Background(), s.run.stack, filepath.Dir(filepath.Dir(s.run.composePath)), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.state.recordStack(s.run.stack.Name, prep.currentHashes)
	s.write(t, changedV2)
	s.runner.composeConfig = composeAnswers("db\n", map[string]string{"web": webBehindEdge}, nil)
	s.runner.errOnCommand = "build"
	return s
}

func (s *refusedStack) write(t *testing.T, compose string) {
	t.Helper()
	writeFile(t, s.run.composePath, compose)
}

func (s *refusedStack) deploy(ctx context.Context) error {
	return s.d.deployStackIfChanged(ctx, s.run.stack, filepath.Dir(filepath.Dir(s.run.composePath)), "", nil, s.state)
}

func (s *refusedStack) marshalledState(t *testing.T) string {
	t.Helper()
	data, err := yaml.Marshal(s.state)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (s *refusedStack) requireRefused(t *testing.T) {
	t.Helper()
	if err := s.deploy(context.Background()); !errors.Is(err, errRolledBuildInactive) {
		t.Fatalf("err = %v, want the deploy refused", err)
	}
}

func TestDeployStack_RefusedRolloutStoresNoHoldAndReportsOnce(t *testing.T) {
	s := newRefusedStack(t)
	before := s.marshalledState(t)

	for range 3 {
		s.requireRefused(t)
	}

	if len(s.runner.calls) != 0 {
		t.Errorf("commands = %v, want none", dockerArgv(s.runner.calls))
	}
	if after := s.marshalledState(t); after != before {
		t.Errorf("state changed:\n%s\nwant:\n%s", after, before)
	}
	if got := failedEvents(s.events, s.run.stack.Name); len(got) != 1 {
		t.Errorf("failed events = %d, want 1", len(got))
	}
	if got := gaugeValue(t, s.run.stack.Name); got != 1 {
		t.Errorf("gauge = %v, want 1", got)
	}
}

func TestDeployStack_RevertOfARefusedChangeRunsNoCommand(t *testing.T) {
	s := newRefusedStack(t)
	s.requireRefused(t)
	s.write(t, recordedV1)
	reads := len(s.runner.configCalls)
	s.events = nil

	if err := s.deploy(context.Background()); err != nil {
		t.Fatalf("err = %v, want the revert to settle", err)
	}

	if len(s.runner.calls) != 0 || len(s.runner.configCalls) != reads {
		t.Errorf("commands = %v, config reads = %d, want none", dockerArgv(s.runner.calls), len(s.runner.configCalls)-reads)
	}
	if got := eventsWithStatus(s.events, events.StatusSkipped); len(got) != 1 {
		t.Errorf("skipped events = %v, want 1", got)
	}
	if got := gaugeValue(t, s.run.stack.Name); got != 0 {
		t.Errorf("gauge = %v, want it cleared", got)
	}
}

func TestDeployStack_RefusedChangeKeepsAnEarlierHold(t *testing.T) {
	s := newRefusedStack(t)
	s.state.hold(s.run.stack.Name, heldChange{Fingerprint: "v2", Status: events.StatusFailed})
	before := s.marshalledState(t)

	s.requireRefused(t)

	if after := s.marshalledState(t); after != before {
		t.Fatalf("state changed:\n%s\nwant:\n%s", after, before)
	}
	s.write(t, recordedV1)
	s.runner.errOnCommand = ""
	if err := s.deploy(context.Background()); err != nil {
		t.Fatalf("revert: %v", err)
	}
	if got := dockerArgv(s.runner.calls); len(got) != 1 || strings.Join(got[0], " ") != convergeArg {
		t.Errorf("commands = %v, want only %q", got, convergeArg)
	}
	if _, held := s.state.heldFor(s.run.stack.Name); held {
		t.Error("the revert must release the hold")
	}
}

func TestDeployStack_RefusesWhenComposeCannotReadARolledService(t *testing.T) {
	s := newRefusedStack(t)
	errDocker := dockerError("env file missing.env not found")
	s.runner.composeConfig = func(args []string) ([]byte, error) {
		if slices.Contains(args, "--services") {
			return []byte("db\n"), nil
		}
		return nil, errDocker
	}

	err := s.deploy(context.Background())

	if !errors.Is(err, errDocker) {
		t.Fatalf("err = %v, want the failed read", err)
	}
	if _, held := s.state.heldFor(s.run.stack.Name); held || len(s.runner.calls) != 0 {
		t.Errorf("held = %v, commands = %v, want neither", held, dockerArgv(s.runner.calls))
	}
}

func TestDeployStack_RefusalEndsWhenTheCheckPasses(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first func([]string) ([]byte, error)
	}{
		{name: "the profile becomes active", first: composeAnswers("db\n", map[string]string{"web": webBehindEdge}, nil)},
		{name: "a failed read works again", first: composeAnswers("", nil, dockerError("daemon gone"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newRefusedStack(t)
			s.runner.composeConfig = tc.first
			if err := s.deploy(context.Background()); err == nil {
				t.Fatal("want the first run refused")
			}
			s.runner.composeConfig = composeAnswers("db\nweb\n", nil, nil)

			err := s.deploy(context.Background())

			if errors.Is(err, ErrHeld) || !slices.ContainsFunc(s.runner.calls, func(c runCall) bool { return slices.Contains(c.args, "build") }) {
				t.Errorf("commands = %v, err = %v, want the build reached", dockerArgv(s.runner.calls), err)
			}
			if got := gaugeValue(t, s.run.stack.Name); got != 0 {
				t.Errorf("gauge = %v, want it cleared", got)
			}
		})
	}
}

func TestDeployStack_ShutdownDuringTheCheckReportsNothing(t *testing.T) {
	s := newRefusedStack(t)
	ctx, cancel := context.WithCancel(context.Background())
	working := s.runner.composeConfig
	s.runner.composeConfig = func([]string) ([]byte, error) {
		cancel()
		return nil, context.Canceled
	}

	if err := s.deploy(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancelled read", err)
	}

	if len(s.events) != 0 {
		t.Errorf("events = %v, want none", s.events)
	}
	s.runner.composeConfig = working
	s.requireRefused(t)
	if got := failedEvents(s.events, s.run.stack.Name); len(got) != 1 {
		t.Errorf("failed events = %d, want the refusal reported as new", len(got))
	}
}

func TestAnnounceRemovedStacks_ClearsARefusal(t *testing.T) {
	s := newRefusedStack(t)
	s.requireRefused(t)
	if got := gaugeValue(t, s.run.stack.Name); got != 1 {
		t.Fatalf("gauge = %v, want it standing before the removal", got)
	}
	cfg := &config.Config{Stacks: []config.Stack{{Name: "other"}}}

	s.d.announceRemovedStacks(context.Background(), cfg, s.state)

	if got := eventsWithStatus(s.events, events.StatusRemoved); len(got) != 1 {
		t.Fatalf("removed events = %v, want 1", got)
	}
	if got := gaugeValue(t, s.run.stack.Name); got != 0 {
		t.Errorf("gauge = %v, want it cleared", got)
	}
}

// A refusal records nothing, so a stack that never deployed is in neither the state nor the queue.
func TestAnnounceRemovedStacks_ClearsARefusalOfANeverDeployedStack(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cfg       func(stack string) *config.Config
		wantGauge float64
		// wantReports counts the failed events once the same refusal is met again.
		wantReports int
	}{
		{name: "gone from the set", wantGauge: 0, wantReports: 2,
			cfg: func(string) *config.Config { return &config.Config{Stacks: []config.Stack{{Name: "other"}}} }},
		{name: "still in the set", wantGauge: 1, wantReports: 1,
			cfg: func(stack string) *config.Config { return &config.Config{Stacks: []config.Stack{{Name: stack}}} }},
		{name: "zero stacks discovered", wantGauge: 1, wantReports: 1,
			cfg: func(string) *config.Config { return &config.Config{StackDiscovery: true} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newRefusedStack(t)
			s.state = newEmptyState()
			s.requireRefused(t)
			if got := gaugeValue(t, s.run.stack.Name); got != 1 {
				t.Fatalf("gauge = %v, want it standing before the removal", got)
			}

			s.d.announceRemovedStacks(context.Background(), tc.cfg(s.run.stack.Name), s.state)

			if got := gaugeValue(t, s.run.stack.Name); got != tc.wantGauge {
				t.Errorf("gauge = %v, want %v", got, tc.wantGauge)
			}
			s.requireRefused(t)
			if got := failedEvents(s.events, s.run.stack.Name); len(got) != tc.wantReports {
				t.Errorf("failed events = %d, want %d", len(got), tc.wantReports)
			}
		})
	}
}
