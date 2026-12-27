package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/events"
)

// Both forms are accepted by docker compose and were once refused by skipper's parser.
var acceptedLaterDocuments = map[string]string{
	"reset behind an alias": "---\nx-p: &p !reset null\nservices:\n  signal: {ports: *p}\n",
	"document end":          "...\nservices:\n  signal: {restart: always}\n",
}

// prepare also returns what would refuse the inputs as a new version.
func (e *upgradeEnv) prepare() (stackPrep, error) {
	prep, err := e.d.prepareStackRun(context.Background(), e.cfg.Stacks[0], e.cfg.StacksBaseDir, "", nil)
	return prep, cmp.Or(err, prep.refusal)
}

func (e *upgradeEnv) mustTrack(files map[string]string, want ...string) stackPrep {
	e.t.Helper()
	for name, content := range files {
		e.write(name, content)
	}
	prep, err := e.prepare()
	if err != nil {
		e.t.Fatal(err)
	}
	for _, name := range want {
		if _, ok := prep.currentHashes[filepath.Join(e.dir, name)]; !ok {
			e.t.Errorf("%s is not tracked: %v", name, prep.currentHashes)
		}
	}
	return prep
}

func newDocumentEnv(t *testing.T) *upgradeEnv {
	t.Helper()
	held := newHeldEnv(t)
	return &upgradeEnv{heldEnv: held, dir: filepath.Dir(held.composePath)}
}

func TestPrepareStackRun_TracksANestedIncludeBehindAnAcceptedLaterDocument(t *testing.T) {
	for name, later := range acceptedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			newDocumentEnv(t).mustTrack(map[string]string{
				"docker-compose.yml": "include: [mid.yml]\n",
				"mid.yml":            "include: [deep.yml]\nservices:\n  signal: {image: a}\n" + later,
				"deep.yml":           "services: {}\n",
			}, "mid.yml", "deep.yml")
		})
	}
}

func TestPrepareStackRun_TracksTheDockerfileOfAnOverrideWithAnAcceptedLaterDocument(t *testing.T) {
	for name, later := range acceptedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			newDocumentEnv(t).mustTrack(map[string]string{
				"docker-compose.yml":          composeWithImage("signal:2"),
				"docker-compose.override.yml": "services:\n  signal:\n    build: {context: ., dockerfile: Dockerfile.prod}\n" + later,
				"Dockerfile.prod":             "FROM signal:2\n",
			}, "Dockerfile.prod")
		})
	}
}

// Without discovery nothing has validated the compose file before this.
func TestPrepareStackRun_KeepsGateAndDockerfileWithAnAcceptedLaterDocument(t *testing.T) {
	for name, later := range acceptedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			prep := newDocumentEnv(t).mustTrack(map[string]string{
				"docker-compose.yml": "services:\n  signal:\n    build: .\n    healthcheck: {test: \"true\"}\n" + later,
				"Dockerfile":         "FROM signal:2\n",
			}, "Dockerfile")

			if prep.run.stack.DeployHealthCheck == nil {
				t.Error("the health gate is not inferred")
			}
		})
	}
}

func TestDeployAllStacks_HoldSurvivesTheUpgradeWithAnAcceptedLaterDocument(t *testing.T) {
	for name, later := range acceptedLaterDocuments {
		t.Run(name, func(t *testing.T) {
			env := newUpgradeEnv(t, map[string]string{
				"docker-compose.yml": "include: [db.yml]\n" + composeWithImage("signal:2") + later,
				"db.yml":             "services: {}\n",
			}, rolledBackHold())
			env.holdOver("inputs2:", "docker-compose.yml", "db.yml")

			env.expect("first run after the upgrade", true)
		})
	}
}

// manyLaterIncludes is a stack whose first document includes a.yml, and so nested.yml, and a later one count more files.
func manyLaterIncludes(count int) map[string]string {
	files := map[string]string{"a.yml": "include: [nested.yml]\n", "nested.yml": "services: {}\n"}
	var later []string
	for i := range count {
		name := fmt.Sprintf("f%d.yml", i)
		files[name] = "services: {}\n"
		later = append(later, name)
	}
	files["docker-compose.yml"] = "include: [a.yml]\n" + composeWithImage("signal:2") + "---\ninclude: [" + strings.Join(later, ", ") + "]\n"
	return files
}

func TestDeployAllStacks_HoldSurvivesTheUpgradeBesideManyLaterIncludes(t *testing.T) {
	env := newUpgradeEnv(t, manyLaterIncludes(63), rolledBackHold())
	prep, err := env.prepare()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.yml", "nested.yml", "f0.yml", "f62.yml"} {
		if _, listed := prep.currentHashes[filepath.Join(env.dir, name)]; !listed {
			t.Errorf("%s is no input", name)
		}
	}
	env.holdOver("", "docker-compose.yml", "a.yml", "nested.yml")

	env.expect("first run after the upgrade", true)
}

func TestPrepareStackRun_FailsWhenLaterDocumentsIncludeTooMany(t *testing.T) {
	env := newDocumentEnv(t)
	for name, content := range manyLaterIncludes(70) {
		env.write(name, content)
	}

	_, err := env.prepare()

	if !errors.Is(err, compose.ErrTooManyReferences) {
		t.Errorf("err = %v, want ErrTooManyReferences", err)
	}
}

func TestDeployAllStacks_FailsAStackWithAnUnreadableLaterDocument(t *testing.T) {
	const broken = "services: {}\n---\nservices: [\n"
	for name, files := range map[string]map[string]string{
		"compose file":  {"docker-compose.yml": composeWithImage("signal:3") + "---\nservices: [\n"},
		"override file": {"docker-compose.override.yml": broken},
		"included file": {"docker-compose.yml": "include: [db.yml]\n" + composeWithImage("signal:3"), "db.yml": broken},
	} {
		t.Run(name, func(t *testing.T) {
			env := newUpgradeEnv(t, map[string]string{"docker-compose.yml": composeWithImage("signal:2")}, rolledBackHold())
			before := env.state().Held["signal"]
			for file, content := range files {
				env.write(file, content)
			}
			env.restart()

			if _, err := env.prepare(); !errors.Is(err, compose.ErrLaterDocument) {
				t.Errorf("err = %v, want ErrLaterDocument", err)
			}
			env.emitted, env.runner.calls = nil, nil
			env.d.SyncAndDeployAll(context.Background(), env.cfg)

			if !slices.ContainsFunc(env.emitted, func(e events.DeployEvent) bool {
				return e.Stack == "signal" && e.Status == events.StatusFailed
			}) {
				t.Errorf("events = %+v, want a failed signal", env.emitted)
			}
			if i := slices.IndexFunc(env.runner.calls, func(c runCall) bool { return isDeployUp(c.args) }); i >= 0 {
				t.Errorf("deployed: %v", env.runner.calls[i])
			}
			if got := env.state().Held["signal"]; got != before {
				t.Errorf("held = %+v, want it unchanged: %+v", got, before)
			}
		})
	}
}
