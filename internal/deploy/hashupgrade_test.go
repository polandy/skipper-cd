package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
)

const heldOverride = "services:\n  signal:\n    environment:\n      A: \"1\"\n"

// upgradeEnv is a heldEnv whose state.yaml holds a change under the inputs an older skipper tracked.
type upgradeEnv struct {
	*heldEnv
	dir string
}

func (e *upgradeEnv) write(name, content string) {
	e.t.Helper()
	path := filepath.Join(e.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	writeFile(e.t, path, content)
}

// newUpgradeEnv writes the files, stores h over their hashes without the untracked ones, and restarts skipper an hour later.
func newUpgradeEnv(t *testing.T, files map[string]string, h heldChange, untracked ...string) *upgradeEnv {
	t.Helper()
	held := newHeldEnv(t)
	env := &upgradeEnv{heldEnv: held, dir: filepath.Dir(held.composePath)}
	for name, content := range files {
		env.write(name, content)
	}
	env.holdCurrentInputs(h, untracked...)
	env.advance(time.Hour)
	return env
}

// holdCurrentInputs stores h over the hashes of the current inputs without the untracked ones, and restarts skipper.
func (e *upgradeEnv) holdCurrentInputs(h heldChange, untracked ...string) {
	e.t.Helper()
	cf, err := parseComposeFile(e.composePath)
	if err != nil {
		e.t.Fatal(err)
	}
	hashes, _, _, err := e.d.hashStackInputs(context.Background(), e.cfg.Stacks[0], e.cfg.StacksBaseDir, e.dir, "", cf)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, path := range untracked {
		if !filepath.IsAbs(path) {
			path = filepath.Join(e.dir, path)
		}
		if _, tracked := hashes[path]; !tracked {
			e.t.Fatalf("%s is no input, so the case tests nothing", path)
		}
		delete(hashes, path)
	}
	h.Fingerprint, h.Since = hashes.fingerprint(), e.clock
	state, err := loadPersistedDeployState(e.stateDir, e.cfg.StacksBaseDir)
	if err != nil {
		e.t.Fatal(err)
	}
	state.hold("signal", h)
	if err := saveDeployState(e.stateDir, state); err != nil {
		e.t.Fatal(err)
	}
	e.restart()
	e.d.notePending("signal", heldKind(h), h.Fingerprint, "old-sha", changeSet{}, nil)
}

func (e *upgradeEnv) restart() { e.d = e.newDeployer(e.reader.files, e.cfg.StacksBaseDir) }

// expect performs a full run and checks that the change is held without an up, or deployed with one.
func (e *upgradeEnv) expect(what string, wantHeld bool) {
	e.t.Helper()
	wantUps, wantStatuses := 1, []events.Status{events.StatusDeploying, events.StatusSuccess}
	if wantHeld {
		wantUps, wantStatuses = 0, []events.Status{events.StatusHeld}
	}
	statuses, ups := e.run("signal")
	if ups != wantUps || !slices.Equal(statuses, wantStatuses) {
		e.t.Fatalf("%s: statuses %v with %d up calls, want %v with %d", what, statuses, ups, wantStatuses, wantUps)
	}
}

func rolledBackHold() heldChange { return heldChange{Status: events.StatusRolledBack} }

func TestDeployAllStacks_HoldOfAnOlderSkipperSurvivesTheUpgrade(t *testing.T) {
	absContext := t.TempDir()
	absDockerfile := filepath.Join(absContext, "Dockerfile")
	writeFile(t, absDockerfile, "FROM signal:2\n")

	for _, tc := range []struct {
		name      string
		files     map[string]string
		untracked []string
	}{
		{"no new input", nil, nil},
		{"override", map[string]string{"docker-compose.override.yml": heldOverride}, []string{"docker-compose.override.yml"}},
		{
			"file the override includes",
			map[string]string{"docker-compose.override.yml": "include: [db.yml]\n", "db.yml": "services: {}\n"},
			[]string{"docker-compose.override.yml", "db.yml"},
		},
		{"Dockerfile in an absolute context", map[string]string{"docker-compose.yml": "services:\n  signal:\n    build: " + absContext + "\n"}, []string{absDockerfile}},
		{
			"file a later document includes",
			map[string]string{"docker-compose.yml": composeWithImage("signal:2") + "---\ninclude: [db.yml]\n", "db.yml": "services: {}\n"},
			[]string{"db.yml"},
		},
		{
			"Dockerfile of a later document's build",
			map[string]string{"docker-compose.yml": composeWithImage("signal:2") + "---\nservices:\n  signal:\n    build: .\n", "Dockerfile": "FROM signal:2\n"},
			[]string{"Dockerfile"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newUpgradeEnv(t, tc.files, rolledBackHold(), tc.untracked...)
			since := env.d.CurrentPending()["signal"].Since
			env.expect("first run after the upgrade", true)
			if p := env.d.CurrentPending()["signal"]; !p.Since.Equal(since) || (len(tc.untracked) > 0 && len(p.FileChanges) != 1+len(tc.untracked)) {
				t.Errorf("pending = %+v, want every changed file, waiting since %s", p, since)
			}
			if h := env.state().Held["signal"]; !h.Since.Equal(since) || h.Status != events.StatusRolledBack {
				t.Errorf("hold = %+v, want it since %s", h, since)
			}
			env.restart()
			env.expect("after a restart", true)

			env.write("docker-compose.yml", composeWithImage("signal:3"))
			env.expect("new push", false)
		})
	}
}

// An override can move a service to another Dockerfile; the older skipper hashed the compose file's.
func TestDeployAllStacks_HoldSurvivesTheUpgradeWhenTheOverrideReplacesTheDockerfile(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.yml": "services:\n  signal:\n    build: .\n", "Dockerfile": "FROM signal:2\n"}, rolledBackHold())
	env.write("Dockerfile.prod", "FROM signal:2\n")
	env.write("docker-compose.override.yml", "services:\n  signal:\n    build:\n      dockerfile: Dockerfile.prod\n")
	env.expect("first run after the upgrade", true)
}

// holdOver stores the hold as an older skipper did: mark, then the fingerprint over exactly the named files.
func (e *upgradeEnv) holdOver(mark string, names ...string) {
	e.t.Helper()
	older := stackFileHashes{}
	for _, name := range names {
		path := filepath.Join(e.dir, name)
		hash, err := hashFile(context.Background(), path)
		if err != nil {
			e.t.Fatal(err)
		}
		older[path] = hash
	}
	state := e.state()
	h := state.Held["signal"]
	h.Fingerprint = mark + older.fingerprint()
	state.hold("signal", h)
	if err := saveDeployState(e.stateDir, state); err != nil {
		e.t.Fatal(err)
	}
	e.restart()
}

// An older skipper read the first document only, so it hashed what a later one replaces or resets.
func TestDeployAllStacks_HoldSurvivesTheUpgradeWhenALaterDocumentDropsAnInput(t *testing.T) {
	image := composeWithImage("signal:2")
	for _, tc := range []struct {
		name    string
		files   map[string]string
		tracked string // the file beside the compose file the older skipper hashed
	}{
		{"Dockerfile replaced", map[string]string{
			"docker-compose.yml": "services:\n  signal:\n    build: .\n---\nservices:\n  signal:\n    build:\n      dockerfile: Dockerfile.prod\n",
			"Dockerfile":         "FROM signal:2\n", "Dockerfile.prod": "FROM signal:2\n",
		}, "Dockerfile"},
		{"extends file replaced", map[string]string{
			"docker-compose.yml": image + "    extends: {file: a.yml, service: app}\n---\nservices:\n  app:\n    extends: {file: b.yml}\n",
			"a.yml":              "services: {}\n", "b.yml": "services: {}\n",
		}, "a.yml"},
		{"include reset", map[string]string{
			"docker-compose.yml": "include: [db.yml]\n" + image + "---\ninclude: !reset []\n",
			"db.yml":             "services: {}\n",
		}, "db.yml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newUpgradeEnv(t, tc.files, rolledBackHold())
			env.holdOver("", "docker-compose.yml", tc.tracked)
			env.expect("first run after the upgrade", true)
		})
	}
}

// A skipper that stored "inputs2:" tracked the override, but read the first document of each file only.
func TestDeployAllStacks_HoldOverFirstDocumentsSurvivesTheUpgrade(t *testing.T) {
	const override = "docker-compose.override.yml"
	env := newUpgradeEnv(t, map[string]string{
		"docker-compose.yml": composeWithImage("signal:2") + "---\ninclude: [db.yml]\n",
		override:             "services:\n  signal:\n    build: .\n---\nservices:\n  signal:\n    build:\n      dockerfile: Dockerfile.prod\n",
		"db.yml":             "services: {}\n",
		"Dockerfile":         "FROM signal:2\n",
		"Dockerfile.prod":    "FROM signal:2\n",
	}, rolledBackHold())
	env.holdOver("inputs2:", "docker-compose.yml", override, "Dockerfile")
	env.expect("first run after the upgrade", true)

	env.write("db.yml", "services: {}\n# fixed\n")
	env.expect("change of a file a later document includes", false)
}

func TestDeployAllStacks_BackoffOfAnOlderSkipperKeepsItsAttempts(t *testing.T) {
	retryAt := time.Date(2026, 10, 7, 4, 0, 0, 0, time.UTC)
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride},
		heldChange{Status: events.StatusFailed, Attempts: 2, RetryAt: retryAt}, "docker-compose.override.yml")
	env.expect("before the next attempt is due", true)
	if h := env.state().Held["signal"]; h.Attempts != 2 || !h.RetryAt.Equal(retryAt) {
		t.Errorf("hold = %+v, want 2 attempts and the next at %s", h, retryAt)
	}

	env.failPull = true
	env.advance(2 * time.Hour)
	env.run("signal")
	if h := env.state().Held["signal"]; h.Attempts != 3 || h.backingOff() {
		t.Errorf("hold = %+v, want it held after the third attempt", h)
	}
}

// Once upgraded, the hold covers the new inputs too.
func TestDeployAllStacks_OverrideChangeReleasesAnUpgradedHold(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	env.expect("first run after the upgrade", true)

	env.write("docker-compose.override.yml", "services: {}\n")
	env.expect("override changed", false)
}

func TestDeployAllStacks_ChangedInputReleasesAHoldOfAnOlderSkipper(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	env.write("docker-compose.yml", composeWithImage("signal:3"))
	env.expect("new push at the upgrade", false)
}

func TestDeployAllStacks_RetryDeploysAHoldOfAnOlderSkipper(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	if err := env.d.RequestRetry("signal"); err != nil {
		t.Fatal(err)
	}
	env.expect("retry", false)
}

// A hold made with the current inputs must not match the older ones, or an override pushed as the fix would stay held.
func TestDeployAllStacks_AddedOverrideReleasesACurrentHold(t *testing.T) {
	held := newHeldEnv(t)
	env := &upgradeEnv{heldEnv: held, dir: filepath.Dir(held.composePath)}
	env.failStart = true
	env.run("signal")
	env.failStart = false
	env.expect("unchanged", true)

	env.write("docker-compose.override.yml", heldOverride)
	env.expect("override added as the fix", false)
}

func TestDeployAllStacks_HoldOfAnOlderSkipperSurvivesUnreadableInputs(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{"docker-compose.override.yml": heldOverride}, rolledBackHold(), "docker-compose.override.yml")
	before := env.state().Held["signal"]
	env.cfg.Stacks[0].WatchDirs = []string{filepath.Join(env.dir, "missing")}
	if statuses, ups := env.run("signal"); ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusFailed}) {
		t.Fatalf("unreadable inputs: statuses %v with %d up calls, want failed without one", statuses, ups)
	}
	if after := env.state().Held["signal"]; after != before {
		t.Errorf("hold = %+v, want it unchanged: %+v", after, before)
	}

	env.cfg.Stacks[0].WatchDirs = nil
	env.expect("readable again", true)
}

// An input may be broken when the run starts and be back once the stack's turn comes, e.g. a host file the stack before it renders.
func TestDeployAllStacks_HoldOfAnOlderSkipperIsComparedAtTheStacksTurn(t *testing.T) {
	const content = "A=1\n"
	for _, tc := range []struct {
		name   string
		damage func(t *testing.T, path string)
	}{
		{"unreadable at the start", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
		{"different at the start", func(t *testing.T, path string) { writeFile(t, path, "A=2\n") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newUpgradeEnv(t, map[string]string{overrideName: heldOverride, "watched/a.env": content}, rolledBackHold(), overrideName)
			watched := filepath.Join(env.dir, "watched")
			env.cfg.Stacks[0].WatchDirs = []string{watched}
			env.holdCurrentInputs(rolledBackHold(), overrideName)

			first := config.Stack{Name: "first", Hooks: config.Hooks{PreDeploy: []string{"render"}}}
			writeStack(t, env.cfg.StacksBaseDir, first.Name)
			env.cfg.Stacks = append([]config.Stack{first}, env.cfg.Stacks...)
			path := filepath.Join(watched, "a.env")
			tc.damage(t, path)
			rendered := false
			env.runner.failFn = func(_ string, args []string) error {
				if slices.Contains(args, "render") {
					rendered = true
					writeFile(t, path, content)
				}
				return nil
			}

			env.expect("first run after the upgrade", true)
			if !rendered {
				t.Fatal("the first stack's hook did not run, so the case tests nothing")
			}
			env.expect("next run", true)
		})
	}
}

// A stack its dependency holds back never reaches the hold check, but its record must not start anew.
func TestDeployAllStacks_BlockedStackKeepsAnOlderHoldAndItsWaitingTime(t *testing.T) {
	env := newUpgradeEnv(t, map[string]string{overrideName: heldOverride}, rolledBackHold(), overrideName)
	since := env.d.CurrentPending()["signal"].Since
	writeStack(t, env.cfg.StacksBaseDir, "first")
	env.cfg.Stacks[0].DependsOn = []string{"first"}
	env.cfg.Stacks = append(env.cfg.Stacks, config.Stack{Name: "first"})
	env.failPull = true

	if statuses, ups := env.run("signal"); ups != 0 || !slices.Equal(statuses, []events.Status{events.StatusBlocked}) {
		t.Fatalf("statuses %v with %d up calls, want blocked without one", statuses, ups)
	}
	if p := env.d.CurrentPending()["signal"]; !p.Since.Equal(since) {
		t.Errorf("waiting since %s, want %s", p.Since, since)
	}
	env.failPull = false
	env.advance(time.Hour)
	env.expect("dependency deployed", true)
}
