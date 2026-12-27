package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
)

const (
	builtBehindEdge = "services:\n  web:\n    build: .\n    image: web:1\n    profiles: [edge]\n  db:\n    image: db:1\n"
	webBehindEdge   = `{"services":{"web":{"profiles":["edge"],"build":{"context":"."}}}}`
)

// composeAnswers fakes what compose config says: the active services, and each named service.
func composeAnswers(active string, named map[string]string, fail error) func(int, []string) ([]byte, error) {
	return func(_ int, args []string) ([]byte, error) {
		switch {
		case !slices.Contains(args, "config"):
			return nil, nil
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
func deployRolled(t *testing.T, files map[string]string, rolled []string, answers func(int, []string) ([]byte, error)) (*recordingRunner, error) {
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
	runner.outputFn = answers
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
	for _, tc := range []struct {
		name, compose, active string
		rolled                []string
		named                 map[string]string
	}{
		{name: "the profile is active", compose: builtBehindEdge, active: "db\nweb\n", rolled: []string{"web"}},
		{name: "the rolled service is not built", compose: imageOnly, active: "db\njob\n", rolled: []string{"web"}},
		{name: "the service behind the profile is not rolled", compose: builtBehindEdge, active: "db\n", rolled: []string{"db"}},
		{name: "no rollout", compose: builtBehindEdge, active: "db\n"},
		{name: "extends without a build", compose: "services:\n  web:\n    extends: {file: base.yml, service: web}\n  job:\n    build: .\n",
			active: "job\n", rolled: []string{"web"}, named: map[string]string{"web": `{"services":{"web":{"profiles":["edge"]}}}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner, err := deployRolled(t, map[string]string{"docker-compose.yml": tc.compose}, tc.rolled, composeAnswers(tc.active, tc.named, nil))

			if errors.Is(err, errRolledBuildInactive) {
				t.Fatalf("refused: %v", err)
			}
			if !slices.ContainsFunc(runner.calls, func(c runCall) bool { return slices.Contains(c.args, "build") }) {
				t.Errorf("commands = %v, err = %v, want the build reached", dockerArgv(runner.calls), err)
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
